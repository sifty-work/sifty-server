package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

type fileFixture struct {
	keysFixture
	mu     sync.Mutex
	models []string
	url    string
}

func startSettingsFileServe(t *testing.T, settings string) *fileFixture {
	t.Helper()
	t.Setenv("BOX_KEY", "")
	f := &fileFixture{keysFixture: keysFixture{dir: t.TempDir()}}
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		b, _ := io.ReadAll(r.Body)
		json.Unmarshal(b, &body)
		f.mu.Lock()
		f.models = append(f.models, body.Model)
		f.mu.Unlock()
		w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(fake.Close)
	f.url = fake.URL + "/v1"
	settings = f.text(settings)
	if err := os.WriteFile(filepath.Join(f.dir, "sifty.yaml"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	port, cancel := startServer(t, f.dir, false)
	t.Cleanup(cancel)
	f.base = fmt.Sprintf("http://127.0.0.1:%d", port)
	return f
}

func (f *fileFixture) text(s string) string { return strings.ReplaceAll(s, "ENDPOINT", f.url) }

func (f *fileFixture) backups(t *testing.T) []string {
	t.Helper()
	paths, _ := filepath.Glob(filepath.Join(f.dir, "backups", "sifty-*.yaml"))
	return paths
}

func (f *fileFixture) check(t *testing.T) {
	t.Helper()
	if body, status := f.call(t, "POST", "/api/providers/box/check", nil); status != http.StatusOK || !strings.Contains(body, `"ok"`) {
		t.Fatalf("check: status %d, body %s", status, body)
	}
}

func (f *fileFixture) providerNames(t *testing.T) string {
	t.Helper()
	body, status := f.call(t, "GET", "/api/models", nil)
	if status != http.StatusOK {
		t.Fatalf("GET /api/models: status %d", status)
	}
	return body
}

const fileStart = "providers:\n  box: {type: openai, model: m1, cost: local, endpoint: ENDPOINT}\n"

func TestSettingsFileWithPlainTextKeyIsRefusedAndNotWritten(t *testing.T) {
	const key = "sk-test-0000invented"
	f := startSettingsFileServe(t, fileStart)
	before := readFile(t, filepath.Join(f.dir, "sifty.yaml"))
	text := before + "  cloud: {type: openai, model: big, cost: paid, api_key: " + key + "}\n"

	body, status := f.call(t, "PUT", "/api/settings/file", map[string]string{"text": text})

	want := "A key is never kept in the settings file. The provider called cloud must take its key from an environment variable or from the server's credential store."
	if status != http.StatusUnprocessableEntity || !strings.Contains(body, want) {
		t.Errorf("PUT: status %d, body %s, want 422 with the key sentence", status, body)
	}
	if got := readFile(t, filepath.Join(f.dir, "sifty.yaml")); got != before {
		t.Errorf("settings file changed:\n%s", got)
	}
	if body, status := f.call(t, "PUT", "/api/settings/file", map[string]string{"text": " \n"}); status != http.StatusUnprocessableEntity || !strings.Contains(body, "The settings file is empty.") {
		t.Errorf("PUT of an empty text: status %d, body %s, want 422", status, body)
	}
	if got := readFile(t, filepath.Join(f.dir, "sifty.yaml")); got != before {
		t.Errorf("settings file changed after an empty save:\n%s", got)
	}
	if got := f.backups(t); len(got) != 0 {
		t.Errorf("backups after a refused save: %v", got)
	}
	if models := f.providerNames(t); strings.Contains(models, "cloud") {
		t.Errorf("GET /api/models lists the refused provider: %s", models)
	}
	logs, _ := f.call(t, "GET", "/api/logs", nil)
	logFiles, _ := filepath.Glob(filepath.Join(f.dir, logDir, "sifty-*.log"))
	var logFileContent []byte
	for _, p := range logFiles {
		b, _ := os.ReadFile(p)
		logFileContent = append(logFileContent, b...)
	}
	for name, got := range map[string]string{"422 body": body, "/api/logs": logs, "log file": string(logFileContent)} {
		if strings.Contains(got, key) {
			t.Errorf("%s holds the key: %s", name, got)
		}
	}
}

func TestSettingsFileSavedFromTheEditorIsUsedAtOnceAndBackedUp(t *testing.T) {
	f := startSettingsFileServe(t, fileStart)
	path := filepath.Join(f.dir, "sifty.yaml")
	first := f.text("# my providers\n"+fileStart) + "  plain: {type: ollama, model: tiny, cost: local}\n"

	body, status := f.call(t, "PUT", "/api/settings/file", map[string]string{"text": first})

	if status != http.StatusOK {
		t.Fatalf("PUT: status %d, body %s", status, body)
	}
	if models := f.providerNames(t); !strings.Contains(models, `"name":"plain"`) {
		t.Errorf("GET /api/models = %s, want the new provider", models)
	}
	if got := readFile(t, path); got != first {
		t.Errorf("settings file = %q, want the text byte for byte", got)
	}
	if got := f.backups(t); len(got) != 1 || readFile(t, got[0]) != first {
		t.Errorf("backups = %v, want one copy of the saved text", got)
	}
	if got, _ := f.call(t, "GET", "/api/settings/file", nil); !strings.Contains(got, `"text":"# my providers\n`) {
		t.Errorf("GET /api/settings/file = %s, want the saved text", got)
	}
	f.check(t)
	second := strings.Replace(first, "model: m1", "model: m2", 1)
	if body, status := f.call(t, "PUT", "/api/settings/file", map[string]string{"text": second}); status != http.StatusOK {
		t.Fatalf("second PUT: status %d, body %s", status, body)
	}
	f.check(t)
	f.mu.Lock()
	defer f.mu.Unlock()
	if got := f.models[len(f.models)-1]; got != "m2" {
		t.Errorf("model of the next call = %q, want m2 (calls so far %v)", got, f.models)
	}
}

func TestSettingsFileRefusalNamesTheLineButNeverTheValue(t *testing.T) {
	const key = "sk-test-0000invented"
	f := startSettingsFileServe(t, fileStart)

	body, status := f.call(t, "PUT", "/api/settings/file", map[string]string{"text": "port: " + key + "\n"})

	if status != http.StatusUnprocessableEntity || !strings.Contains(body, "Line 1: a value has the wrong type.") {
		t.Errorf("PUT: status %d, body %s, want 422 naming line 1", status, body)
	}
	logs, _ := f.call(t, "GET", "/api/logs", nil)
	logFiles2, _ := filepath.Glob(filepath.Join(f.dir, logDir, "sifty-*.log"))
	var logFileContent2 []byte
	for _, p := range logFiles2 {
		b, _ := os.ReadFile(p)
		logFileContent2 = append(logFileContent2, b...)
	}
	for name, got := range map[string]string{"422 body": body, "/api/logs": logs, "log file": string(logFileContent2)} {
		if strings.Contains(got, key[:7]) {
			t.Errorf("%s holds part of the value: %s", name, got)
		}
	}
}
