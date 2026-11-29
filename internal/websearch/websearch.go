package websearch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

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

type QuotaError struct{ Provider string }

func (e QuotaError) Error() string { return "Web search: the " + e.Provider + " quota is used up" }

var ErrNotConfigured = errors.New("No web search provider is set.")

const (
	maxResults  = 10
	maxBody     = 4 << 20
	callTimeout = 30 * time.Second
	queryGap    = time.Second
)

var quotaStatuses = []int{402, 429, 432, 433}

type Client struct {
	store   *config.Store
	key     func(env string) string
	offline bool
	http    *http.Client
	urls    map[string]string

	mu    sync.Mutex
	quota map[string]int
	next  time.Time
}

func New(store *config.Store, key func(env string) string, offline bool) *Client {
	return &Client{
		store:   store,
		key:     key,
		offline: offline,
		http: &http.Client{
			Timeout:       callTimeout,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		urls: map[string]string{
			"brave":     "https://api.search.brave.com/res/v1/web/search",
			"firecrawl": "https://api.firecrawl.dev/v2/search",
			"tavily":    "https://api.tavily.com/search",
		},
		quota: map[string]int{},
	}
}

type item struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type answer struct {
	Web     struct{ Results []item } `json:"web"`
	Results []item                   `json:"results"`
	Data    struct{ Web []item }     `json:"data"`
}

func (c *Client) Search(ctx context.Context, q string) ([]Result, error) {
	if c.offline {
		return nil, fetch.ErrOffline
	}
	name := c.store.Get().WebSearch
	i := slices.IndexFunc(config.SearchProviders, func(p config.SearchProvider) bool { return p.Name == name })
	if i < 0 {
		return nil, ErrNotConfigured
	}
	p := config.SearchProviders[i]
	key := c.key(p.KeyEnv)
	if key == "" {
		return nil, fmt.Errorf("The %s key is not set.", p.Label)
	}
	if err := c.waitSlot(ctx); err != nil {
		return nil, err
	}
	req, err := c.request(ctx, p.Name, q, key)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("Web search with %s failed: %w", p.Label, err)
	}
	defer resp.Body.Close()
	monthly := false
	if p.Name == "brave" {
		remaining := resp.Header.Get("X-RateLimit-Remaining")
		c.noteBraveQuota(remaining)
		n, ok := lastInt(remaining)
		monthly = ok && n > 0
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests && monthly:
		return nil, fmt.Errorf("Web search with %s is rate limited; try again shortly.", p.Label)
	case slices.Contains(quotaStatuses, resp.StatusCode):
		return nil, QuotaError{Provider: p.Label}
	case err != nil:
		return nil, fmt.Errorf("Web search with %s failed: reading the answer.", p.Label)
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("Web search with %s answered HTTP %d.", p.Label, resp.StatusCode)
	}
	var a answer
	if json.Unmarshal(body, &a) != nil {
		return nil, fmt.Errorf("Web search with %s gave an answer that is not understood.", p.Label)
	}
	var out []Result
	for _, it := range slices.Concat(a.Web.Results, a.Results, a.Data.Web) {
		if it.URL != "" && len(out) < maxResults {
			out = append(out, Result{Title: it.Title, URL: it.URL})
		}
	}
	return out, nil
}

func (c *Client) waitSlot(ctx context.Context) error {
	c.mu.Lock()
	now := time.Now()
	at := c.next
	if at.Before(now) {
		at = now
	}
	c.next = at.Add(queryGap)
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

func lastInt(header string) (int, bool) {
	_, last, found := strings.Cut(header, ",")
	if !found {
		last = header
	}
	n, err := strconv.Atoi(strings.TrimSpace(last))
	return n, err == nil
}

func (c *Client) request(ctx context.Context, provider, q, key string) (*http.Request, error) {
	endpoint := c.urls[provider]
	if provider == "brave" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?count="+strconv.Itoa(maxResults)+"&q="+url.QueryEscape(q), nil)
		if err == nil {
			req.Header.Set("X-Subscription-Token", key)
			req.Header.Set("Accept", "application/json")
		}
		return req, err
	}
	limit := map[string]string{"firecrawl": "limit", "tavily": "max_results"}[provider]
	body, _ := json.Marshal(map[string]any{"query": q, limit: maxResults})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err == nil {
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Type", "application/json")
	}
	return req, err
}

func (c *Client) noteBraveQuota(header string) {
	if n, ok := lastInt(header); ok {
		c.mu.Lock()
		c.quota["brave"] = n
		c.mu.Unlock()
	}
}

type searchProvider struct {
	Name      string `json:"name"`
	Label     string `json:"label"`
	QuotaLeft *int   `json:"quotaLeft,omitempty"`
}

type webSearchResp struct {
	Provider  string           `json:"provider"`
	Providers []searchProvider `json:"providers"`
}

type webSearchPatch struct {
	Provider string `json:"provider"`
}

func (c *Client) view() webSearchResp {
	out := webSearchResp{Provider: c.store.Get().WebSearch}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, p := range config.SearchProviders {
		v := searchProvider{Name: p.Name, Label: p.Label}
		if n, ok := c.quota[p.Name]; ok {
			v.QuotaLeft = &n
		}
		out.Providers = append(out.Providers, v)
	}
	out.Providers = append(out.Providers, searchProvider{Name: config.NoSearch, Label: "None"})
	return out
}

func (c *Client) Handler() func(*http.Request, struct{}) (webSearchResp, error) {
	return func(*http.Request, struct{}) (webSearchResp, error) { return c.view(), nil }
}

func (c *Client) PatchHandler() func(*http.Request, webSearchPatch) (webSearchResp, error) {
	return func(_ *http.Request, req webSearchPatch) (webSearchResp, error) {
		err := c.store.Update(func(cfg *config.Config) error {
			cfg.WebSearch = req.Provider
			return nil
		})
		return c.view(), err
	}
}
