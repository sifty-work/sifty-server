package websearch

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/fetch"
)

type Result struct {
	Title string
	URL   string
}

type WebSearch interface {
	Search(ctx context.Context, q string) ([]Result, error)
}

type QuotaError struct{}

func (QuotaError) Error() string { return "Web search: the shared search quota is used up for today" }

var ErrNotConfigured = errors.New("No web search provider is set.")

const (
	maxResults  = 10
	maxBody     = 4 << 20
	callTimeout = 30 * time.Second
)

var (
	keyStatuses   = []int{http.StatusUnauthorized, http.StatusForbidden}
	quotaStatuses = []int{402, 432, 433}
	untilRestart  = time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)
)

var errRefused = errors.New("refused")

type refusal struct {
	at    time.Time
	kind  string
	until time.Time
}

type Client struct {
	store   *config.Store
	key     func(env string) string
	offline bool
	log     *slog.Logger
	http    *http.Client
	urls    map[string]string
	now     func() time.Time
	gap     time.Duration

	mu      sync.Mutex
	refused map[string]refusal
	next    time.Time
}

func New(store *config.Store, key func(env string) string, offline bool, log *slog.Logger) *Client {
	return &Client{
		store:   store,
		key:     key,
		offline: offline,
		log:     log,
		http: &http.Client{
			Timeout:       callTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		urls: map[string]string{
			"tavily":     "https://api.tavily.com/search",
			"firecrawl":  "https://api.firecrawl.dev/v2/search",
			"langsearch": "https://api.langsearch.com/v1/web-search",
		},
		now:     time.Now,
		gap:     time.Second,
		refused: map[string]refusal{},
	}
}

type item struct {
	Title string `json:"title"`
	Name  string `json:"name"`
	URL   string `json:"url"`
}

type answer struct {
	Results []item `json:"results"`
	Data    struct {
		Web      []item
		WebPages struct{ Value []item } `json:"webPages"`
	}
}

type answeredKey struct{}

func Answering(ctx context.Context) (context.Context, *string) {
	name := new(string)
	return context.WithValue(ctx, answeredKey{}, name), name
}

func (c *Client) Search(ctx context.Context, q string) ([]Result, error) {
	if c.offline {
		return nil, fetch.ErrOffline
	}
	on := c.store.Get().WebSearch
	var failed error
	usable := false
	for _, p := range config.SearchProviders {
		key := c.key(p.KeyEnv)
		if !slices.Contains(on, p.Name) || key == "" {
			continue
		}
		usable = true
		if c.skipped(p.Name) {
			continue
		}
		out, err := c.ask(ctx, p, q, key)
		switch {
		case err == nil:
			if name, ok := ctx.Value(answeredKey{}).(*string); ok {
				*name = p.Name
			}
			return out, nil
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case !errors.Is(err, errRefused):
			failed = err
		}
	}
	switch {
	case !usable:
		return nil, ErrNotConfigured
	case failed != nil:
		return nil, failed
	}
	return nil, QuotaError{}
}

func (c *Client) ask(ctx context.Context, p config.SearchProvider, q, key string) ([]Result, error) {
	if err := c.waitSlot(ctx); err != nil {
		return nil, err
	}
	limit := map[string]string{"tavily": "max_results", "firecrawl": "limit", "langsearch": "count"}[p.Name]
	payload, _ := json.Marshal(map[string]any{"query": q, limit: maxResults})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.urls[p.Name], bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Web search with %s failed: %w", p.Label, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	switch {
	case slices.Contains(keyStatuses, resp.StatusCode) || slices.Contains(quotaStatuses, resp.StatusCode):
		c.refuse(p.Name, resp.StatusCode)
		return nil, errRefused
	case err != nil:
		return nil, fmt.Errorf("Web search with %s failed: reading the answer.", p.Label)
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, fmt.Errorf("Web search with %s is rate limited; try again shortly.", p.Label)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("Web search with %s answered HTTP %d.", p.Label, resp.StatusCode)
	}
	var a answer
	if json.Unmarshal(body, &a) != nil || p.Name == "langsearch" && a.Data.WebPages.Value == nil {
		return nil, fmt.Errorf("Web search with %s gave an answer that is not understood.", p.Label)
	}
	var out []Result
	for _, it := range slices.Concat(a.Results, a.Data.Web, a.Data.WebPages.Value) {
		if it.URL != "" && len(out) < maxResults {
			out = append(out, Result{Title: cmp.Or(it.Title, it.Name), URL: it.URL})
		}
	}
	return out, nil
}

func (c *Client) skipped(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.refused[name].until.After(c.now())
}

func (c *Client) refuse(name string, status int) {
	now := c.now()
	r := refusal{at: now, kind: "quota", until: now.UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)}
	if slices.Contains(keyStatuses, status) {
		r.kind, r.until = "key", untilRestart
		c.log.Warn("shared search key refused", "provider", name, "status", status)
	}
	c.mu.Lock()
	c.refused[name] = r
	c.mu.Unlock()
}

func (c *Client) waitSlot(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(c.gap)
	c.mu.Unlock()
	if !at.After(now) {
		return nil
	}
	t := time.NewTimer(at.Sub(now))
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type searchRefusal struct {
	At   string `json:"at"`
	Kind string `json:"kind"`
}

type searchProvider struct {
	Name    string         `json:"name"`
	Label   string         `json:"label"`
	On      bool           `json:"on"`
	KeySet  bool           `json:"keySet"`
	Refusal *searchRefusal `json:"refusal,omitempty"`
}

type webSearchResp struct {
	Providers []searchProvider `json:"providers"`
}

type webSearchPatch struct {
	Name string `json:"name"`
	On   bool   `json:"on"`
}

func (c *Client) view() webSearchResp {
	on := c.store.Get().WebSearch
	c.mu.Lock()
	defer c.mu.Unlock()
	out := webSearchResp{Providers: []searchProvider{}}
	for _, p := range config.SearchProviders {
		v := searchProvider{Name: p.Name, Label: p.Label, On: slices.Contains(on, p.Name), KeySet: c.key(p.KeyEnv) != ""}
		if r, ok := c.refused[p.Name]; ok {
			v.Refusal = &searchRefusal{At: r.at.UTC().Format(time.RFC3339), Kind: r.kind}
		}
		out.Providers = append(out.Providers, v)
	}
	return out
}

func (c *Client) Handler() func(*http.Request, struct{}) (webSearchResp, error) {
	return func(*http.Request, struct{}) (webSearchResp, error) { return c.view(), nil }
}

func (c *Client) PatchHandler() func(*http.Request, webSearchPatch) (webSearchResp, error) {
	return func(_ *http.Request, req webSearchPatch) (webSearchResp, error) {
		i := slices.IndexFunc(config.SearchProviders, func(p config.SearchProvider) bool { return p.Name == req.Name })
		switch {
		case i < 0:
			return webSearchResp{}, apperr.Invalid{Message: "That is not a search provider."}
		case req.On && c.key(config.SearchProviders[i].KeyEnv) == "":
			return webSearchResp{}, apperr.Conflict{Message: "This provider cannot be switched on without its key in the server's credential store."}
		}
		err := c.store.Update(func(cfg *config.Config) error {
			cfg.WebSearch = slices.DeleteFunc(slices.Clone(cfg.WebSearch), func(n string) bool { return n == req.Name })
			if req.On {
				cfg.WebSearch = append(cfg.WebSearch, req.Name)
			}
			return nil
		})
		return c.view(), err
	}
}
