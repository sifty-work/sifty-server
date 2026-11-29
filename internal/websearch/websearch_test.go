package websearch

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/config"
)

const searchKey = "search-key-invented-0123456789"

func clientFor(t *testing.T, provider string, srv *httptest.Server) *Client {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sifty.yaml")
	if err := os.WriteFile(path, []byte("web_search: "+provider+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store, _, err := config.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	c := New(store, func(string) string { return searchKey }, false)
	c.urls[provider] = srv.URL
	return c
}

func TestQuotaRefusalNamesProviderAndHidesKey(t *testing.T) {
	for _, tc := range []struct {
		provider, label string
		status          int
		body            string
	}{
		{"brave", "Brave", 429, `{"type":"ErrorResponse","error":{"code":"RATE_LIMITED","detail":"rejected ` + searchKey + `"}}`},
		{"tavily", "Tavily", 432, `{"detail":{"error":"This request exceeds your plan's set usage limit (` + searchKey + `)."}}`},
		{"firecrawl", "Firecrawl", 402, `{"success":false,"error":"Insufficient credits for ` + searchKey + `"}`},
	} {
		t.Run(tc.provider, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			results, err := clientFor(t, tc.provider, srv).Search(t.Context(), "invented role")

			var quota QuotaError
			if !errors.As(err, &quota) || quota.Provider != tc.label {
				t.Fatalf("Search = %v, %v, want a quota error naming %s", results, err, tc.label)
			}
			if strings.Contains(err.Error(), searchKey) || !strings.Contains(err.Error(), tc.label) {
				t.Errorf("error text = %q, want the provider named and no key", err)
			}
		})
	}
}
