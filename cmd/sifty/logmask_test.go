package main

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func closedEndpoint(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := l.Addr().String()
	l.Close()
	return "http://" + addr
}

func TestServerLogsHideHeldKeysCarriedByAProviderError(t *testing.T) {
	const envKey = "env-key-0123456789"
	const fileKey = "file-key-0123456789"
	t.Setenv("BOX_KEY", envKey)
	dir := t.TempDir()
	credDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(credDir, "sifty.OTHER_KEY"), []byte(fileKey+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rejected "+r.URL.Path+" "+r.Header.Get("Authorization"), http.StatusUnauthorized)
	}))
	t.Cleanup(provider.Close)
	cfg := fmt.Sprintf("providers:\n  box: {type: openai, model: m, cost: local, endpoint: %q, key_env: BOX_KEY}\nwork: {reading: box}\n", provider.URL+"/"+fileKey+"/"+envKey)
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open seed db: %v", err)
	}
	addHarnessAccount(t, d)
	v := insertFullVacancy(t, d, "https://jobs.example.com/mask", "Backend Engineer", "Stackworks")
	var companyKey string
	d.QueryRow(`SELECT substr(identity, 1, instr(identity, '|') - 1) FROM vacancy WHERE id=?`, v).Scan(&companyKey)
	ts := time.Now().UTC().Format(time.RFC3339)
	if _, err := d.Exec(`INSERT INTO job (kind,subject,priority,state,attempts,not_before,progress,error,params,created,updated)
		VALUES ('read_model',?,10,'queued',0,?,'{}','',NULL,?,?)`, companyKey, ts, ts, ts); err != nil {
		t.Fatalf("seed job: %v", err)
	}
	seedFacts(t, d, v, "mask", "Fluent German")
	d.Close()

	var stderr lockedBuffer
	_, cancel := startServerWithStderr(t, dir, false, &stderr)
	logsDir := filepath.Join(dir, logDir)
	readAllLogs := func() string {
		files, _ := filepath.Glob(filepath.Join(logsDir, "sifty-*.log"))
		var out []byte
		for _, p := range files {
			b, _ := os.ReadFile(p)
			out = append(out, b...)
		}
		return string(out)
	}
	waitFor(t, 10*time.Second, func() bool {
		return strings.Contains(readAllLogs(), "runner: job failed") && strings.Contains(stderr.String(), "runner: job failed")
	})
	cancel()

	for name, text := range map[string]string{"log files": readAllLogs(), "standard error": stderr.String()} {
		if strings.Contains(text, envKey) || strings.Contains(text, fileKey) {
			t.Errorf("%s holds a key", name)
		}
		if !strings.Contains(text, "/***/***/") {
			t.Errorf("%s does not show the masked address of the failed call", name)
		}
		if !strings.Contains(text, "status 401") {
			t.Errorf("%s does not show the provider's refusal as the failure", name)
		}
	}
}

func seedOldLogs(t *testing.T, dir, first, second string) (string, string) {
	t.Helper()
	logs := filepath.Join(dir, logDir)
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(logs, "sifty-2026-11-18.log")
	current := filepath.Join(logs, "sifty-2026-11-20.log")
	for path, text := range map[string]string{older: first, current: second} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return older, current
}

func TestOldLogLinesLoseHeldKeysAtStart(t *testing.T) {
	const envKey = "env-key-0123456789"
	const fileKey = "file-key-0123456789"
	t.Setenv("BOX_KEY", envKey)
	dir := t.TempDir()
	credDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(credDir, "sifty.OTHER_KEY"), []byte(fileKey+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	cfg := fmt.Sprintf("providers:\n  box: {type: openai, model: m, cost: local, endpoint: %q, key_env: BOX_KEY}\n", closedEndpoint(t))
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	rotated, current := seedOldLogs(t, dir,
		`{"time":"t1","level":"WARN","msg":"call failed","err":"GET /`+fileKey+`/x"}`+"\n"+
			`time=t2 level=ERROR msg="call failed" err="Bearer `+envKey+`"`+"\n"+
			`{"time":"t3","level":"INFO","msg":"plain line"}`+"\n",
		`{"time":"t4","level":"WARN","msg":"`+envKey+` and `+fileKey+`"}`+"\n"+
			`{"time":"t5","level":"INFO","msg":"other line"}`+"\n")

	_, cancel := startServer(t, dir, true)
	cancel()

	for path, want := range map[string]string{
		rotated: `{"time":"t1","level":"WARN","msg":"call failed","err":"GET /***/x"}` + "\n" +
			`time=t2 level=ERROR msg="call failed" err="Bearer ***"` + "\n" +
			`{"time":"t3","level":"INFO","msg":"plain line"}` + "\n",
		current: `{"time":"t4","level":"WARN","msg":"*** and ***"}` + "\n" +
			`{"time":"t5","level":"INFO","msg":"other line"}` + "\n",
	} {
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		text := string(got)
		if strings.Contains(text, envKey) || strings.Contains(text, fileKey) {
			t.Errorf("%s still holds a key", filepath.Base(path))
		}
		if !strings.HasPrefix(text, want) {
			t.Errorf("%s: old lines are not the scrubbed old lines", filepath.Base(path))
		}
		if path == rotated && text != want {
			t.Errorf("sifty.log.1: changed beyond the scrub")
		}
	}
	if info, err := os.Stat(rotated); err != nil || info.Mode().Perm() != 0600 {
		t.Errorf("sifty.log.1 mode after scrub: %v, %v", info, err)
	}
	if left, _ := filepath.Glob(filepath.Join(dir, logDir, "*.scrub-*")); len(left) > 0 {
		t.Errorf("temporary files left in logs: %v", left)
	}
	today := time.Now().Format("2006-01-02")
	todayLog := filepath.Join(dir, logDir, "sifty-"+today+".log")
	todayGot, _ := os.ReadFile(todayLog)
	if !strings.Contains(string(todayGot), "Listening on") {
		t.Errorf("today's log file: missing Listening on")
	}
}

func TestOldLogFilesWithoutKeysAreNotRewritten(t *testing.T) {
	t.Setenv("BOX_KEY", "env-key-0123456789")
	dir := t.TempDir()
	credDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(credDir, "sifty.OTHER_KEY"), []byte("file-key-0123456789\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	cfg := fmt.Sprintf("providers:\n  box: {type: openai, model: m, cost: local, endpoint: %q, key_env: BOX_KEY}\n", closedEndpoint(t))
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	old := `{"time":"t1","level":"INFO","msg":"nothing secret"}` + "\n"
	rotated, current := seedOldLogs(t, dir, old, old)
	past := time.Now().Add(-48 * time.Hour).Truncate(time.Second)
	if err := os.Chtimes(rotated, past, past); err != nil {
		t.Fatal(err)
	}

	_, cancel := startServer(t, dir, true)
	cancel()

	if info, err := os.Stat(rotated); err != nil || !info.ModTime().Equal(past) {
		t.Errorf("sifty.log.1 was written: %v, %v", info, err)
	}
	if got, _ := os.ReadFile(rotated); string(got) != old {
		t.Errorf("sifty.log.1 content changed")
	}
	got, _ := os.ReadFile(current)
	if string(got) != old {
		t.Errorf("old log file without keys was modified: got %q, want %q", string(got), old)
	}
	today := time.Now().Format("2006-01-02")
	todayLog := filepath.Join(dir, logDir, "sifty-"+today+".log")
	todayGot, _ := os.ReadFile(todayLog)
	if !strings.Contains(string(todayGot), "Listening on") {
		t.Errorf("today's log file: missing Listening on")
	}
}

func TestSearchKeyFromEnvironmentIsMaskedInLogs(t *testing.T) {
	keys := map[string]string{"TAVILY_API_KEY": "search-key-invented-0123456789", "FIRECRAWL_API_KEY": "search-key-invented-1111111111", "LANGSEARCH_API_KEY": "search-key-invented-2222222222"}
	for env, key := range keys {
		t.Setenv(env, key)
	}
	dir := t.TempDir()
	port, cancel := startServer(t, dir, false)
	t.Cleanup(cancel)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	today := time.Now().Format("2006-01-02")
	logPath := filepath.Join(dir, logDir, "sifty-"+today+".log")
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range keys {
		f.WriteString(logLine("ERROR", "search failed with "+key, "error", "echoed "+key))
	}
	f.Close()

	resp, err2 := http.Get(base + "/api/logs")
	if err2 != nil {
		t.Fatalf("GET /api/logs: %v", err2)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	body := string(b)

	for _, key := range keys {
		if strings.Contains(body, key) {
			t.Errorf("logs = %s, want every search key masked", body)
		}
	}
	if !strings.Contains(body, "search failed with ***") {
		t.Errorf("logs = %s, want the search keys masked", body)
	}
}
