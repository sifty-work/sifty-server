package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestServeCreatesDataFolderWithRestrictedPermissions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "newdata")
	port, cancel := startServer(t, dir, true)
	defer cancel()

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("data dir not created: %v", err)
	}
	if info.Mode().Perm() != 0700 {
		t.Errorf("data dir permissions: got %o, want 0700", info.Mode().Perm())
	}

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/status", port))
	if err != nil {
		t.Fatalf("GET /api/status: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Errorf("/api/status: got %d, want 200", resp.StatusCode)
	}
}

func TestSecondServeOnSameFolderIsRefused(t *testing.T) {
	dir := t.TempDir()
	_, cancel := startServer(t, dir, true)
	defer cancel()

	var stderr bytes.Buffer
	ctx := context.Background()
	err := run(ctx, []string{"serve", "--data-dir", dir, "--port", "0"}, io.Discard, &stderr)

	if err == nil {
		t.Fatal("second serve should return an error")
	}
	if !strings.Contains(stderr.String(), "Another Sifty is already running") {
		t.Errorf("second serve: stderr %q", stderr.String())
	}
	if !strings.Contains(stderr.String(), dir) {
		t.Errorf("second serve message should include the path, stderr: %q", stderr.String())
	}
}

func TestConfigDefaultsPrintsValidYAML(t *testing.T) {
	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"config", "defaults"}, &stdout, io.Discard); err != nil {
		t.Fatalf("config defaults: %v", err)
	}
	if stdout.Len() == 0 {
		t.Fatal("config defaults: empty output")
	}
}

type recoveredNotice struct {
	File string `json:"file"`
	Text string `json:"text"`
}

func recoveredAtStart(t *testing.T, dir string) []recoveredNotice {
	t.Helper()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/status", port))
	if err != nil {
		t.Fatalf("GET /api/status: %v", err)
	}
	defer resp.Body.Close()
	var status struct {
		Recovered []recoveredNotice `json:"recovered"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&status); err != nil {
		t.Fatalf("parse status: %v", err)
	}
	return status.Recovered
}

func brokenFileIn(t *testing.T, dir, prefix string) string {
	t.Helper()
	matches, _ := filepath.Glob(filepath.Join(dir, prefix+".broken-*"))
	if len(matches) != 1 {
		t.Fatalf("want one %s.broken-* file in %s, got %v", prefix, dir, matches)
	}
	return filepath.Base(matches[0])
}

func TestRefusedValueIsPutAsideAndBackupRestoredWithTheSentenceInStatus(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backups", "sifty-20240101T120000.000000000Z.yaml"), []byte("port: 9191\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte("collection:\n  max_age_months: 5000\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got := recoveredAtStart(t, dir)
	if len(got) != 1 || got[0].File != "sifty.yaml" {
		t.Fatalf("recovered = %+v", got)
	}
	want := "Your settings file could not be used and was moved to " + brokenFileIn(t, dir, "sifty.yaml") + ". " +
		"The age limit is a whole number of months, from 1 to 1200, or empty for no limit. " +
		"The settings were restored from the backup backups/sifty-20240101T120000.000000000Z.yaml."
	if got[0].Text != want {
		t.Errorf("text = %q\nwant   %q", got[0].Text, want)
	}
}

func TestUnknownConfigKeyIsNamedAndNothingIsMovedOrRestored(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte("unknown_top_key: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	got := recoveredAtStart(t, dir)
	want := "Your settings file has settings this version does not use; they were ignored: unknown_top_key."
	if len(got) != 1 || got[0].File != "sifty.yaml" || got[0].Text != want {
		t.Errorf("recovered = %+v, want text %q", got, want)
	}
	if matches, _ := filepath.Glob(filepath.Join(dir, "sifty.yaml.broken-*")); len(matches) != 0 {
		t.Errorf("settings file was moved: %v", matches)
	}
}

func TestSiteDescriptionsWithDuplicatedHostArePutAsideAndSaidSo(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "vocab"), 0700); err != nil {
		t.Fatal(err)
	}
	sites := "sites:\n  - host: board.example.com\n    module: feed\n  - host: board.example.com\n    module: links\n"
	if err := os.WriteFile(filepath.Join(dir, "vocab", "sites.yaml"), []byte(sites), 0600); err != nil {
		t.Fatal(err)
	}
	got := recoveredAtStart(t, dir)
	want := "Your site descriptions file vocab/sites.yaml could not be used and was moved to " + brokenFileIn(t, filepath.Join(dir, "vocab"), "sites.yaml") + ". " +
		"The host board.example.com is listed twice. The built-in site descriptions are used."
	if len(got) != 1 || got[0].File != "sites.yaml" || got[0].Text != want {
		t.Errorf("recovered = %+v, want text %q", got, want)
	}
}

func TestPortZeroTakesAFreePortNotDefaultPort(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()

	if port == 7373 {
		t.Error("--port 0 should not listen on the default port 7373")
	}
	if port <= 0 {
		t.Errorf("--port 0 should resolve to a positive port number, got %d", port)
	}
}

func TestReplayFetchesFromFixtureAndLogsUnrecordedAddress(t *testing.T) {
	replayDir := t.TempDir()
	boardBody := `{"company":{"name":"TestCo"},"jobs":[{"id":1,"title":"Engineer","absolute_url":"https://boards.greenhouse.io/testco/jobs/1","content":"<p>Job</p>"}]}`
	if err := os.WriteFile(filepath.Join(replayDir, "board.json"), []byte(boardBody), 0600); err != nil {
		t.Fatal(err)
	}
	index := `{"entries":[{"url":"https://boards-api.greenhouse.io/v1/boards/testco/jobs?content=true","status":200,"content_type":"application/json","body_file":"board.json"}]}`
	if err := os.WriteFile(filepath.Join(replayDir, "index.json"), []byte(index), 0600); err != nil {
		t.Fatal(err)
	}

	dataDir := t.TempDir()
	port, cancel := startServer(t, dataDir, true, "--replay", replayDir)
	defer cancel()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	postJSON := func(path, body string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("POST %s: %v", path, err)
		}
		resp.Body.Close()
	}

	postJSON("/api/sources", `{"url":"https://boards.greenhouse.io/testco"}`)
	postJSON("/api/sources", `{"url":"https://feeds.unrecorded.example.com/jobs.xml"}`)

	postJSON("/api/collection/start", `{"force":true}`)

	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		resp, err := http.Get(base + "/api/status")
		if err != nil {
			time.Sleep(100 * time.Millisecond)
			continue
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if strings.Contains(string(body), `"lastRun":{`) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	logFiles, _ := filepath.Glob(filepath.Join(dataDir, "logs", "sifty-*.log"))
	var logBytes []byte
	for _, p := range logFiles {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("reading log: %v", err)
		}
		logBytes = append(logBytes, b...)
	}
	logText := string(logBytes)
	if !strings.Contains(logText, "replay: not recorded") {
		t.Error("log should contain 'replay: not recorded' for the unrecorded address")
	}
	if !strings.Contains(logText, "feeds.unrecorded.example.com") {
		t.Errorf("log should include the unrecorded URL; log:\n%s", logText)
	}
}

func TestVersionCommand(t *testing.T) {
	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"version"}, &stdout, io.Discard); err != nil {
		t.Fatalf("version: %v", err)
	}
	out := strings.TrimSpace(stdout.String())
	if out == "" {
		t.Fatal("version: empty output")
	}
}

func TestVersionControllerKeysAreLowercase(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte("controller:\n  name: Example Corp\n  address: 1 Main St\n  email: admin@example.com\n"), 0600); err != nil {
		t.Fatalf("write settings: %v", err)
	}
	port, cancel := startServer(t, dir, true)
	defer cancel()

	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/api/version", port))
	if err != nil {
		t.Fatalf("GET /api/version: %v", err)
	}
	defer resp.Body.Close()
	var body map[string]json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	ctrl, ok := body["controller"]
	if !ok {
		t.Fatal("controller missing from /api/version response")
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(ctrl, &keys); err != nil {
		t.Fatalf("unmarshal controller: %v", err)
	}
	for _, want := range []string{"name", "address", "email"} {
		if _, ok := keys[want]; !ok {
			t.Errorf("controller key %q missing; got keys: %v", want, keys)
		}
	}
}

func TestDocumentUploadLimitUsesRealServerWiring(t *testing.T) {
	const (
		documentLimit = 10 * 1024 * 1024
		documentsPath = "/api/documents"
	)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pdftotext"), []byte("#!/bin/sh\n/bin/cat >/dev/null\nprintf 'Sample document'\n"), 0755); err != nil {
		t.Fatalf("write fake PDF reader: %v", err)
	}
	t.Setenv("PATH", bin)

	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()

	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	files := filepath.Join(dir, filesDirName)
	request := func(t *testing.T, method, path, contentType string, body io.Reader) *http.Response {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, base+path, body)
		if err != nil {
			t.Fatalf("build %s %s: %v", method, path, err)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}
	fixture := func(size int, prefix, suffix string) string {
		return prefix + strings.Repeat("a", size-len(prefix)-len(suffix)) + suffix
	}

	over := fixture(documentLimit+1, "Sample text\n", "\n")
	for _, tc := range []struct {
		name        string
		knownLength bool
	}{
		{"known length", true},
		{"unknown length", false},
	} {
		t.Run("reject one byte over with "+tc.name, func(t *testing.T) {
			var body io.Reader = strings.NewReader(over)
			if !tc.knownLength {
				body = io.NopCloser(body)
			}
			resp := request(t, http.MethodPost, documentsPath+"?name=oversize.txt", "text/plain", body)
			if tc.knownLength && resp.StatusCode != http.StatusRequestEntityTooLarge {
				t.Errorf("upload status = %d, want 413", resp.StatusCode)
			} else if resp.StatusCode < 400 || resp.StatusCode >= 500 {
				t.Errorf("upload status = %d, want a client error", resp.StatusCode)
			}
			list, status := apiGet(t, base, documentsPath)
			documents, ok := list["documents"].([]any)
			if status != http.StatusOK || !ok || len(documents) != 0 {
				t.Errorf("documents after rejected upload: status %d, body %v; want an empty list", status, list)
			}
			err := filepath.WalkDir(files, func(path string, entry fs.DirEntry, err error) error {
				if path == files && os.IsNotExist(err) {
					return nil
				}
				if err == nil && !entry.IsDir() {
					t.Errorf("rejected upload left a file at %s", path)
				}
				return err
			})
			if err != nil {
				t.Errorf("inspect stored originals: %v", err)
			}
		})
	}

	for _, tc := range []struct {
		name, contentType, prefix, suffix string
	}{
		{"sample.pdf", "application/pdf", "%PDF-1.4\n", "\n%%EOF\n"},
		{"sample.md", "text/markdown", "# Sample notes\n", "\n"},
		{"sample.txt", "text/plain", "Sample notes\n", "\n"},
	} {
		t.Run("accept exactly 10 MiB of "+tc.name, func(t *testing.T) {
			original := fixture(documentLimit, tc.prefix, tc.suffix)
			resp := request(t, http.MethodPost, documentsPath+"?name="+tc.name, tc.contentType, strings.NewReader(original))
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("upload status = %d, want 200", resp.StatusCode)
			}
			var doc struct {
				ID int64 `json:"id"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&doc); err != nil || doc.ID <= 0 {
				t.Fatalf("upload returned document ID %d: %v", doc.ID, err)
			}
			path := fmt.Sprintf("%s/%d/original", documentsPath, doc.ID)
			download := request(t, http.MethodGet, path, "", nil)
			if download.StatusCode != http.StatusOK {
				t.Fatalf("original status = %d, want 200", download.StatusCode)
			}
			stored, err := io.ReadAll(download.Body)
			if err != nil {
				t.Fatalf("read original: %v", err)
			}
			if !bytes.Equal(stored, []byte(original)) {
				t.Errorf("downloaded original differs from upload: got %d bytes, sent %d", len(stored), len(original))
			}
		})
	}

	for _, tc := range []struct {
		name, method, path, contentType, prefix, suffix string
		limit                                           int
	}{
		{"profile photo", http.MethodPut, "/api/me/photo", "image/png", "\x89PNG\r\n\x1a\n", "", 2 * 1024 * 1024},
		{"pasted document", http.MethodPost, documentsPath, "application/json", `{"name":"Notes","text":"`, `"}`, 2 * 1024 * 1024},
		{"profile JSON", http.MethodPatch, "/api/me", "application/json", `{"displayName":"`, `"}`, 1024 * 1024},
	} {
		t.Run("preserve limit for "+tc.name, func(t *testing.T) {
			body := strings.NewReader(fixture(tc.limit+1, tc.prefix, tc.suffix))
			resp := request(t, tc.method, tc.path, tc.contentType, body)
			if resp.StatusCode != http.StatusRequestEntityTooLarge {
				t.Errorf("status for %d bytes = %d, want 413", tc.limit+1, resp.StatusCode)
			}
		})
	}
}
