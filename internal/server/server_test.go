package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/server"
)

func newTestServer(t *testing.T, routes func(*http.ServeMux)) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{
		Version: "test",
		Port:    9999,
		Offline: false,
		Debug:   false,
		Logger:  logger,
		Static:  nil,
		Session: func(*http.Request) (server.Who, error) { return server.Who{Account: 1, Admin: true}, nil },
	}, routes)
	ts := httptest.NewServer(h)
	ts.Client().Transport = &portRewriteTransport{base: ts.Client().Transport, host: "127.0.0.1:9999"}
	t.Cleanup(ts.Close)
	return ts
}

type portRewriteTransport struct {
	base http.RoundTripper
	host string
}

func (t *portRewriteTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	r2 := r.Clone(r.Context())
	r2.Host = t.host
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(r2)
}

func getJSON(t *testing.T, ts *httptest.Server, path string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	req.Host = "127.0.0.1:9999"
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

func TestCredentialRefusedWithJSON(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{Port: 9999, Logger: logger, Site: "www.example.com"}, nil)
	ts := httptest.NewServer(h)
	defer ts.Close()
	for _, tc := range []struct {
		name, host, origin string
	}{
		{"wrong host", "evil.example.com", ""},
		{"foreign origin", "127.0.0.1:9999", "http://evil.example.com"},
		{"foreign origin on the site", "www.example.com", "https://other.example"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/status", nil)
			req.Host = tc.host
			if tc.origin != "" {
				req.Header.Set("Origin", tc.origin)
			}
			resp, err := ts.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusForbidden {
				t.Errorf("%s: got %d, want 403", tc.name, resp.StatusCode)
			}
			var body map[string]string
			json.NewDecoder(resp.Body).Decode(&body)
			if body["error"] == "" {
				t.Errorf("%s: response must have 'error' key", tc.name)
			}
		})
	}
}

func TestPostContentTypeEnforced(t *testing.T) {
	ts := newTestServer(t, func(mux *http.ServeMux) {
		mux.HandleFunc("POST /api/test", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/test", strings.NewReader(`{"key":"val"}`))
	req.Host = "127.0.0.1:9999"
	req.Header.Set("Content-Type", "text/plain")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnsupportedMediaType {
		t.Errorf("non-JSON POST: got %d, want 415", resp.StatusCode)
	}
	req, _ = http.NewRequest(http.MethodPost, ts.URL+"/api/test", strings.NewReader(`{}`))
	req.Host = "127.0.0.1:9999"
	req.Header.Set("Content-Type", "application/json")
	resp, err = ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent {
		t.Errorf("JSON POST: got %d, want 204", resp.StatusCode)
	}
}

func TestPanicInHandlerReturns500WithLogID(t *testing.T) {
	ts := newTestServer(t, func(mux *http.ServeMux) {
		mux.HandleFunc("GET /api/panic", func(w http.ResponseWriter, r *http.Request) {
			panic("deliberate panic in test")
		})
	})

	status, body := getJSON(t, ts, "/api/panic")
	if status != http.StatusInternalServerError {
		t.Errorf("panic handler: got %d, want 500", status)
	}
	msg, _ := body["error"].(string)
	if !strings.Contains(msg, "Internal error, see log #") {
		t.Errorf("panic handler message: got %q", msg)
	}
	if strings.Contains(msg, "deliberate panic") {
		t.Error("Go panic text must not reach the response")
	}
}

func TestTheClientPageIsRevalidatedAndHashedAssetsAreCachedForAYear(t *testing.T) {
	static := fstest.MapFS{
		"index.html":           &fstest.MapFile{Data: []byte(`<html>app</html>`)},
		"assets/index-ab12.js": &fstest.MapFile{Data: []byte(`console.log("hi")`)},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{Port: 9999, Logger: logger, Static: static}, nil)
	ts := httptest.NewServer(h)
	defer ts.Close()
	for path, want := range map[string]string{
		"/":                     "no-cache",
		"/some/deep/route":      "no-cache",
		"/assets/index-ab12.js": "public, max-age=31536000, immutable",
	} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.Host = "127.0.0.1:9999"
		resp, err := ts.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if got := resp.Header.Get("Cache-Control"); resp.StatusCode != 200 || got != want {
			t.Errorf("%s = %d with Cache-Control %q, want 200 with %q", path, resp.StatusCode, got, want)
		}
	}
}

func TestAMissingAssetIsNotFoundRatherThanThePage(t *testing.T) {
	static := fstest.MapFS{"index.html": &fstest.MapFile{Data: []byte(`<html>app</html>`)}}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{Port: 9999, Logger: logger, Static: static}, nil)
	ts := httptest.NewServer(h)
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/assets/index-old1.js", nil)
	req.Host = "127.0.0.1:9999"
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 404 || strings.Contains(string(body), "<html>") {
		t.Errorf("a missing asset = %d %q, want 404 without the page", resp.StatusCode, body)
	}
}
