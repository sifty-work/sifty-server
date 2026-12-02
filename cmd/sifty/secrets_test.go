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

type keysFixture struct {
	base, dir string
	mu        sync.Mutex
}

func (f *keysFixture) call(t *testing.T, method, path string, payload any) (string, int) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		b, _ := json.Marshal(payload)
		body = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(method, f.base+path, body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b), resp.StatusCode
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAKeyInTheCredentialFolderReachesItsProvider(t *testing.T) {
	const key = "cred-key-invented-0123456789"
	t.Setenv("EXAMPLE_API_KEY", "")

	credDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(credDir, "sifty.EXAMPLE_API_KEY"), []byte(key+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)

	dir := t.TempDir()
	var mu sync.Mutex
	var gotAuth string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		gotAuth = r.Header.Get("Authorization")
		mu.Unlock()
		w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	t.Cleanup(fake.Close)
	settings := fmt.Sprintf("providers:\n  box: {type: openai, model: m, cost: local, endpoint: %q, key_env: EXAMPLE_API_KEY}\nwork: {shortlist_check: box}\n", fake.URL+"/v1")
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	port, cancel := startServer(t, dir, false)
	t.Cleanup(cancel)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	body, status := apiSend(t, "POST", base, "/api/providers/box/check", nil)
	if status != http.StatusOK || body["state"] != "ok" {
		t.Fatalf("check: status %d, body %v", status, body)
	}

	mu.Lock()
	auth := gotAuth
	mu.Unlock()
	if auth != "Bearer "+key {
		t.Errorf("Authorization = %q, want %q", auth, "Bearer "+key)
	}
}
