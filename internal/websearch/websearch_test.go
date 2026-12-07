package websearch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/config"
)

type reply struct {
	status int
	body   string
	hang   bool
}

type fakes struct {
	mu      sync.Mutex
	replies map[string]reply
	asked   []string
}

func found(provider, title string) reply {
	item := fmt.Sprintf(`{"title":%q,"name":%q,"url":"https://example.test/%s"}`, title, title, provider)
	switch provider {
	case "firecrawl":
		return reply{status: 200, body: `{"success":true,"data":{"web":[` + item + `]}}`}
	case "langsearch":
		return reply{status: 200, body: `{"code":200,"data":{"webPages":{"value":[` + item + `]}}}`}
	}
	return reply{status: 200, body: `{"results":[` + item + `]}`}
}

func (f *fakes) set(provider string, r reply) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.replies[provider] = r
}

func (f *fakes) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.asked
	f.asked = nil
	return out
}

func newClient(t *testing.T, on ...string) (*Client, *fakes, *time.Time) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sifty.yaml")
	if err := os.WriteFile(path, []byte("web_search: ["+strings.Join(on, ",")+"]\n"), 0600); err != nil {
		t.Fatal(err)
	}
	store, _, err := config.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakes{replies: map[string]reply{}}
	c := New(store, func(env string) string { return "key-invented-" + env }, false, slog.Default())
	c.gap = 0
	c.http.Timeout = 100 * time.Millisecond
	clock := time.Date(2030, 3, 4, 10, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return clock }
	for _, p := range config.SearchProviders {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			io.Copy(io.Discard, r.Body)
			f.mu.Lock()
			f.asked = append(f.asked, p.Name)
			rep := f.replies[p.Name]
			f.mu.Unlock()
			if rep.hang {
				<-r.Context().Done()
				return
			}
			w.WriteHeader(rep.status)
			w.Write([]byte(rep.body))
		}))
		t.Cleanup(srv.Close)
		c.urls[p.Name] = srv.URL
	}
	return c, f, &clock
}

var all = []string{"tavily", "firecrawl", "langsearch"}

func search(t *testing.T, c *Client) (title string, err error) {
	t.Helper()
	results, _, err := c.Search(t.Context(), "invented role")
	if len(results) > 0 {
		title = results[0].Title
	}
	return title, err
}

func TestAProviderOutOfQuotaIsSkippedUntilMidnight(t *testing.T) {
	c, f, clock := newClient(t, all...)
	f.set("tavily", reply{status: 432})
	f.set("firecrawl", found("firecrawl", "from firecrawl"))
	f.set("langsearch", found("langsearch", "from langsearch"))

	title, err := search(t, c)
	if asked := f.take(); err != nil || title != "from firecrawl" || !slices.Equal(asked, []string{"tavily", "firecrawl"}) {
		t.Fatalf("first search = %q, %v, asked %v, want Firecrawl's results after Tavily", title, err, asked)
	}

	f.set("tavily", found("tavily", "from tavily"))
	title, err = search(t, c)
	if asked := f.take(); err != nil || title != "from firecrawl" || !slices.Equal(asked, []string{"firecrawl"}) {
		t.Fatalf("search before midnight = %q, %v, asked %v, want Firecrawl only", title, err, asked)
	}

	*clock = clock.Add(14*time.Hour + time.Minute)
	title, err = search(t, c)
	if asked := f.take(); err != nil || title != "from tavily" || !slices.Equal(asked, []string{"tavily"}) {
		t.Fatalf("search after midnight = %q, %v, asked %v, want Tavily asked again", title, err, asked)
	}
}

func TestAProviderThatRefusesTheKeyIsSkippedUntilANewClient(t *testing.T) {
	c, f, clock := newClient(t, all...)
	f.set("tavily", reply{status: 401})
	f.set("firecrawl", found("firecrawl", "from firecrawl"))

	title, err := search(t, c)
	if asked := f.take(); err != nil || title != "from firecrawl" || !slices.Equal(asked, []string{"tavily", "firecrawl"}) {
		t.Fatalf("first search = %q, %v, asked %v, want Firecrawl in the same search", title, err, asked)
	}

	*clock = clock.Add(72 * time.Hour)
	f.set("tavily", found("tavily", "from tavily"))
	if _, err := search(t, c); err != nil || !slices.Equal(f.take(), []string{"firecrawl"}) {
		t.Fatalf("Tavily was asked again after a refused key without a restart: %v", err)
	}

	restarted, _, _ := newClient(t, all...)
	restarted.urls = c.urls
	if title, err := search(t, restarted); err != nil || title != "from tavily" {
		t.Fatalf("search after a restart = %q, %v, want Tavily asked again", title, err)
	}
}

func TestAProviderThatFailsIsSkippedForThatSearchOnly(t *testing.T) {
	for _, tc := range []struct {
		name string
		rep  reply
	}{
		{"no answer in time", reply{hang: true}},
		{"asking to slow down", reply{status: 429}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, f, _ := newClient(t, all...)
			f.set("tavily", reply{status: 432})
			f.set("firecrawl", tc.rep)
			f.set("langsearch", found("langsearch", "from langsearch"))

			title, err := search(t, c)
			if asked := f.take(); err != nil || title != "from langsearch" || !slices.Equal(asked, []string{"tavily", "firecrawl", "langsearch"}) {
				t.Fatalf("first search = %q, %v, asked %v, want LangSearch in the same search", title, err, asked)
			}

			f.set("firecrawl", found("firecrawl", "from firecrawl"))
			title, err = search(t, c)
			if asked := f.take(); err != nil || title != "from firecrawl" || !slices.Equal(asked, []string{"firecrawl"}) {
				t.Fatalf("next search = %q, %v, asked %v, want Firecrawl asked again before midnight", title, err, asked)
			}
		})
	}
}

func TestEveryProviderSkippedForThatSearchIsAFailureNotAQuotaError(t *testing.T) {
	c, f, _ := newClient(t, all...)
	f.set("tavily", reply{status: 432})
	f.set("firecrawl", reply{status: 429})
	f.set("langsearch", reply{status: 429})

	_, err := search(t, c)

	var quota QuotaError
	if err == nil || errors.As(err, &quota) {
		t.Fatalf("err = %v, want a failure that is not a quota error", err)
	}
}

func TestAnAnswerWithNoResultsEndsTheChain(t *testing.T) {
	c, f, _ := newClient(t, all...)
	f.set("tavily", reply{status: 200, body: `{"results":[]}`})

	results, provider, err := c.Search(t.Context(), "invented role")

	if asked := f.take(); err != nil || len(results) != 0 || provider != "tavily" || !slices.Equal(asked, []string{"tavily"}) {
		t.Fatalf("Search = %v from %q, %v, asked %v, want no results from Tavily alone", results, provider, err, asked)
	}
}

func TestALangSearchAnswerWithoutWebPagesIsAFailureForThatSearch(t *testing.T) {
	c, f, _ := newClient(t, "langsearch")
	f.set("langsearch", reply{status: 200, body: `{"code":200,"data":{}}`})

	results, _, err := c.Search(t.Context(), "invented role")

	var quota QuotaError
	if err == nil || errors.As(err, &quota) || len(results) != 0 {
		t.Fatalf("Search = %v, %v, want a failure and no results", results, err)
	}
	if again, _, err := c.Search(t.Context(), "invented role"); err == nil || len(again) != 0 || len(f.take()) != 2 {
		t.Fatalf("second Search = %v, %v, want LangSearch asked again", again, err)
	}
}

func TestSettingsRowsShowTheKeyStateAndTheLastRefusalButNeverTheKey(t *testing.T) {
	c, f, _ := newClient(t, "tavily")
	c.key = func(env string) string {
		if env == "TAVILY_API_KEY" {
			return "key-invented-tavily"
		}
		return ""
	}
	f.set("tavily", reply{status: 432, body: `{"detail":"over the limit for key-invented-tavily"}`})
	_, err := search(t, c)
	if err == nil || strings.Contains(err.Error(), "key-invented") {
		t.Fatalf("err = %v, want a quota error without the key", err)
	}

	got, _ := json.Marshal(c.view())

	want := `{"providers":[{"name":"tavily","label":"Tavily","on":true,"keySet":true,"refusal":{"at":"2030-03-04T10:00:00Z","kind":"quota"}},{"name":"firecrawl","label":"Firecrawl","on":false,"keySet":false},{"name":"langsearch","label":"LangSearch","on":false,"keySet":false}]}`
	if string(got) != want || strings.Contains(string(got), "key-invented") {
		t.Fatalf("view = %s, want %s", got, want)
	}
}
