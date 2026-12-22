package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type logsFixture struct {
	dir  string
	base string
	stop func()
}

func logLine(level, msg string, attrs ...string) string {
	line := fmt.Sprintf(`{"time":"2026-11-20T10:00:00+01:00","level":%q,"msg":%q`, level, msg)
	for i := 0; i+1 < len(attrs); i += 2 {
		line += fmt.Sprintf(`,%q:%q`, attrs[i], attrs[i+1])
	}
	return line + "}\n"
}

func writeLog(t *testing.T, dir, name string, lines ...string) {
	t.Helper()
	logs := filepath.Join(dir, logDir)
	if err := os.MkdirAll(logs, 0700); err != nil {
		t.Fatalf("make logs dir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(logs, name), []byte(strings.Join(lines, "")), 0600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

func startLogsServe(t *testing.T, dir string, settings string) logsFixture {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(settings), 0600); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	port, cancel := startServer(t, dir, true)
	t.Cleanup(cancel)
	return logsFixture{dir: dir, base: fmt.Sprintf("http://127.0.0.1:%d", port)}
}

func getLogs(t *testing.T, base string) logsResp {
	t.Helper()
	body, status := apiGet(t, base, "/api/logs")
	if status != http.StatusOK {
		t.Fatalf("GET /api/logs: status %d", status)
	}
	b, _ := json.Marshal(body)
	var out logsResp
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decode logs: %v", err)
	}
	return out
}

func attr(e logEntry, key string) string {
	for _, a := range e.Attrs {
		if a.Key == key {
			return a.Value
		}
	}
	return ""
}

func TestLogsMaskHeldKeysInMessagesAndAttributes(t *testing.T) {
	const envKey = "env-key-0123456789"
	const fileKey = "file-key-0123456789"
	t.Setenv("BOX_KEY", envKey)
	dir := t.TempDir()
	credDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(credDir, "sifty.OTHER_KEY"), []byte(fileKey+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(credDir, "sifty.SHORT"), []byte("abc\n"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	writeLog(t, dir, "sifty-2026-11-20.log",
		logLine("ERROR", "call failed with "+envKey, "error", "bad token "+fileKey+" and "+envKey, "note", "abc stays"),
	)
	s := startLogsServe(t, dir, "providers:\n  box: {type: openai, model: m, endpoint: \"http://127.0.0.1:9\", key_env: BOX_KEY}\n")

	entries := getLogs(t, s.base).Entries
	if len(entries) != 1 {
		t.Fatalf("entries = %+v, want 1", entries)
	}
	e := entries[0]
	if e.Message != "call failed with ***" || attr(e, "error") != "bad token *** and ***" || attr(e, "note") != "abc stays" {
		t.Errorf("entry = %+v, want keys masked and a short secret left alone", e)
	}
}
