package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/extension"
	"github.com/sifty-works/sifty-server/internal/runner"
)

func TestExtensionOriginOnlyOnExtensionRoutes(t *testing.T) {
	port, cancel := startServer(t, t.TempDir(), true)
	defer cancel()
	origin, err := extension.Origin()
	if err != nil {
		t.Fatal(err)
	}
	local := fmt.Sprintf("http://127.0.0.1:%d", port)

	send := func(method, path, from string) int {
		t.Helper()
		req, _ := http.NewRequest(method, local+path, strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		if from != "" {
			req.Header.Set("Origin", from)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}

	if got := send(http.MethodPost, "/api/extension/fill", origin); got == http.StatusForbidden {
		t.Errorf("extension origin on /api/extension/fill: got %d, want it accepted", got)
	}
	for _, path := range []string{"/api/status", "/api/extension/../status", "/api/extension/%2e%2e/status"} {
		if got := send(http.MethodGet, path, origin); got != http.StatusForbidden {
			t.Errorf("extension origin on GET %s: got %d, want 403", path, got)
		}
	}
	if got := send(http.MethodPatch, "/api/models", origin); got != http.StatusForbidden {
		t.Errorf("extension origin on PATCH /api/models: got %d, want 403", got)
	}
	if got := send(http.MethodPost, "/api/extension/fill", "chrome-extension://"+strings.Repeat("a", 32)); got != http.StatusForbidden {
		t.Errorf("another extension's origin on /api/extension/fill: got %d, want 403", got)
	}
	if got := send(http.MethodGet, "/api/status", local); got != http.StatusOK {
		t.Errorf("local origin on /api/status: got %d, want 200", got)
	}
}

func TestExtensionCVIsOnlyTheMarkedDocument(t *testing.T) {
	d := openTestDB(t)
	base := newRouteServer(t, d, runner.New(d, nil, time.Now, nil))
	upload := func(name, body string) string {
		t.Helper()
		resp, err := http.Post(base+"/api/documents?name="+name, "application/pdf", strings.NewReader(body))
		if err != nil {
			t.Fatalf("upload %s: %v", name, err)
		}
		defer resp.Body.Close()
		var doc map[string]any
		json.NewDecoder(resp.Body).Decode(&doc)
		return fmt.Sprintf("%.0f", doc["id"])
	}
	mark := func(id string) {
		t.Helper()
		if out, status := apiSend(t, http.MethodPatch, base, "/api/documents/"+id, map[string]any{"cv": true}); status != http.StatusOK {
			t.Fatalf("mark %s: status %d: %v", id, status, out)
		}
	}
	cv := func() (string, int, string) {
		t.Helper()
		resp, err := http.Get(base + "/api/extension/cv")
		if err != nil {
			t.Fatalf("GET cv: %v", err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return string(body), resp.StatusCode, resp.Header.Get("Content-Disposition")
	}

	first := upload("first.pdf", "%PDF-1.4 first invented résumé")
	second := upload("second.pdf", "%PDF-1.4 second invented résumé")

	if body, status, _ := cv(); status != http.StatusNotFound || strings.Contains(body, "invented") || !strings.Contains(body, "Mark your CV in Profile") {
		t.Errorf("nothing marked: status %d body %q, want 404 and no file", status, body)
	}
	mark(first)
	if body, status, disposition := cv(); status != http.StatusOK || body != "%PDF-1.4 first invented résumé" || !strings.Contains(disposition, "first.pdf") {
		t.Errorf("first marked: status %d body %q disposition %q, want the first file", status, body, disposition)
	}
	mark(second)
	if body, status, _ := cv(); status != http.StatusOK || body != "%PDF-1.4 second invented résumé" {
		t.Errorf("mark moved to the second: status %d body %q, want only the second file", status, body)
	}
}
