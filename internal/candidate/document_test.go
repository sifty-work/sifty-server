package candidate_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/server"
)

func newDocServer(t *testing.T, d *db.DB) *httptest.Server {
	return newDocServerWithFiles(t, d, t.TempDir())
}

func newDocServerWithFiles(t *testing.T, d *db.DB, filesDir string) *httptest.Server {
	t.Helper()
	return newDocServerWithPDF(t, d, filesDir, candidate.ProgramText{Program: filepath.Join(t.TempDir(), "absent")})
}

func newDocServerWithPDF(t *testing.T, d *db.DB, filesDir string, pdfText candidate.TextSource) *httptest.Server {
	t.Helper()
	return newDocServerWithReaders(t, d, filesDir, candidate.Readers{PDF: pdfText})
}

func newDocServerWithReaders(t *testing.T, d *db.DB, filesDir string, readers candidate.Readers) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{
		Version:           "test",
		Port:              9999,
		Logger:            logger,
		BinaryUploadPaths: []string{"/api/me/photo", "/api/documents"},
		Session:           func(*http.Request) (server.Who, error) { return server.Who{Account: 1, Admin: true}, nil },
	}, func(mux *http.ServeMux) {
		candidate.RegisterRoutes(mux, d, filesDir, readers, testOwners{d}, logger, nil, nil, func(string) bool { return false }, nil)
	})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func uploadDoc(t *testing.T, ts *httptest.Server, name string, body []byte, contentType string) (map[string]any, int) {
	t.Helper()
	url := ts.URL + "/api/documents"
	if name != "" {
		url += "?name=" + name
	}
	req, _ := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	req.Host = "127.0.0.1:9999"
	req.Header.Set("Content-Type", contentType)
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("POST /api/documents: %v", err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return out, resp.StatusCode
}

func buildPDF() []byte {
	return []byte("%PDF-1.4 fake pdf content for testing purposes only")
}

func TestUploadKindsTable(t *testing.T) {
	cases := []struct {
		name          string
		filename      string
		body          []byte
		ct            string
		wantKind      string
		wantState     string
		wantCharCount float64
	}{
		{
			name:          "txt kind state and exact charCount",
			filename:      "notes.txt",
			body:          []byte("hello world"),
			ct:            "text/plain",
			wantKind:      "txt",
			wantState:     "ready",
			wantCharCount: float64(len([]rune("hello world"))),
		},
		{
			name:          "md kind state and exact charCount",
			filename:      "readme.md",
			body:          []byte("# Title"),
			ct:            "text/plain",
			wantKind:      "md",
			wantState:     "ready",
			wantCharCount: float64(len([]rune("# Title"))),
		},
	}

	d := openTestDB(t)
	ts := newDocServer(t, d)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, status := uploadDoc(t, ts, tc.filename, tc.body, tc.ct)
			if status != http.StatusOK {
				t.Fatalf("upload %s: status %d, body: %v", tc.filename, status, out)
			}
			if out["kind"] != tc.wantKind {
				t.Errorf("kind = %v, want %v", out["kind"], tc.wantKind)
			}
			if out["state"] != tc.wantState {
				t.Errorf("state = %v, want %v", out["state"], tc.wantState)
			}
			if out["charCount"] != tc.wantCharCount {
				t.Errorf("charCount = %v, want %v", out["charCount"], tc.wantCharCount)
			}
		})
	}
}

func docText(t *testing.T, ts *httptest.Server, id any) (string, int) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("%s/api/documents/%.0f/text", ts.URL, id), nil)
	req.Host = "127.0.0.1:9999"
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("GET text: %v", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b), resp.StatusCode
}

func refreshDoc(t *testing.T, ts *httptest.Server, id any) map[string]any {
	t.Helper()
	out, status := send(t, ts, http.MethodPost, fmt.Sprintf("/api/documents/%.0f/refresh", id), map[string]any{})
	if status != http.StatusOK {
		t.Fatalf("refresh: status %d, body: %v", status, out)
	}
	return out
}

func TestRefreshReadsAStoredPdfOnceTheProgramIsInstalled(t *testing.T) {
	work := t.TempDir()
	program := filepath.Join(work, "pdftotext.sh")
	ts := newDocServerWithPDF(t, openTestDB(t), t.TempDir(), candidate.ProgramText{Program: program})

	out, _ := uploadDoc(t, ts, "cv.pdf", buildPDF(), "application/pdf")
	if out["state"] != "unavailable" {
		t.Fatalf("state = %v, want unavailable", out["state"])
	}
	script := fmt.Sprintf("echo run >> %s/calls\nprintf 'Jane Roe'", work)
	if err := os.WriteFile(program, []byte("#!/bin/sh\n"+script), 0755); err != nil {
		t.Fatalf("write script: %v", err)
	}

	item := refreshDoc(t, ts, out["id"])
	if item["state"] != "ready" || item["stateReason"] != nil || item["charCount"] != float64(8) {
		t.Errorf("after refresh: %v, want ready with 8 characters and no reason", item)
	}
	if text, _ := docText(t, ts, out["id"]); text != "Jane Roe" {
		t.Errorf("text = %q, want Jane Roe", text)
	}
	refreshDoc(t, ts, out["id"])
	if calls, _ := os.ReadFile(filepath.Join(work, "calls")); strings.Count(string(calls), "run") != 1 {
		t.Errorf("program ran %q times, want once: a document with text is not read again", calls)
	}
}

func TestFileNamingPreventsPathTraversalAndCollision(t *testing.T) {
	d := openTestDB(t)
	baseDir := t.TempDir()
	filesDir := baseDir + "/files"
	ts := newDocServerWithFiles(t, d, filesDir)

	out1, s1 := uploadDoc(t, ts, "../../escape.txt", []byte("escape content"), "text/plain")
	if s1 != http.StatusOK {
		t.Fatalf("escape upload: status %d, body: %v", s1, out1)
	}
	out2, s2 := uploadDoc(t, ts, "CV.txt", []byte("content one"), "text/plain")
	if s2 != http.StatusOK {
		t.Fatalf("cv1 upload: status %d", s2)
	}
	out3, s3 := uploadDoc(t, ts, "CV.txt", []byte("content two"), "text/plain")
	if s3 != http.StatusOK {
		t.Fatalf("cv2 upload: status %d", s3)
	}

	baseEntries, err := os.ReadDir(baseDir)
	if err != nil {
		t.Fatalf("ReadDir baseDir: %v", err)
	}
	if len(baseEntries) != 1 || baseEntries[0].Name() != "files" {
		names := make([]string, len(baseEntries))
		for i, e := range baseEntries {
			names[i] = e.Name()
		}
		t.Errorf("baseDir contains %v, want only [files] (path traversal may have written outside)", names)
	}

	fileEntries, err := os.ReadDir(filesDir + "/1")
	if err != nil {
		t.Fatalf("ReadDir filesDir: %v", err)
	}
	if len(fileEntries) != 3 {
		t.Fatalf("filesDir has %d files, want 3", len(fileEntries))
	}
	for _, e := range fileEntries {
		if !strings.HasPrefix(e.Name(), "doc_") {
			t.Errorf("file %q should be named doc_N", e.Name())
		}
	}

	for _, tc := range []struct {
		out     map[string]any
		content string
	}{
		{out1, "escape content"},
		{out2, "content one"},
		{out3, "content two"},
	} {
		idStr := fmt.Sprintf("%.0f", tc.out["id"])
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/documents/"+idStr+"/original", nil)
		req.Host = "127.0.0.1:9999"
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatalf("GET /original: %v", err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Errorf("/original status %d, want 200", resp.StatusCode)
		}
		if string(body) != tc.content {
			t.Errorf("original content %q, want %q", string(body), tc.content)
		}
	}
}

func TestTextEndpointUnavailableForPdf(t *testing.T) {
	d := openTestDB(t)
	ts := newDocServer(t, d)

	out, _ := uploadDoc(t, ts, "cv.pdf", buildPDF(), "application/pdf")
	id := out["id"]
	idStr := fmt.Sprintf("%.0f", id)

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/documents/"+idStr+"/text", nil)
	req.Host = "127.0.0.1:9999"
	resp, _ := ts.Client().Do(req)
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("pdf text endpoint: status %d, want 404", resp.StatusCode)
	}
}
