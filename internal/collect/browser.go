package collect

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"time"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/runner"
)

const (
	KindBrowser = "collect_browser"

	readInBrowser    = "Read in your browser"
	waitingForChrome = "Waiting for your browser: open Chrome with the Sifty extension"
	browserMinWait   = 3 * time.Hour
	browserWaitSpan  = 3 * time.Hour
)

type Browser struct {
	Enabled func(ctx context.Context, account int64) bool
	Present func(account int64) bool
	Pages   func(account int64) fetch.Browser
}

type browserJob struct {
	Account int64 `json:"account"`
}

func (c *Collector) browserOn(ctx context.Context, account int64) bool {
	return c.Browser != nil && c.Browser.Enabled(ctx, account)
}

func (c *Collector) blockedForServer(key string) bool {
	status, errText := c.lastServerRead(key)
	return status == "error" && errText == fetch.UserText(fetch.ErrBlocked)
}

func (c *Collector) browserDue(key string) bool {
	jobID, started, found := c.lastBrowserRead(key)
	if !found {
		return true
	}
	wait := browserMinWait + time.Duration(rand.New(rand.NewPCG(uint64(jobID), 0)).Int64N(int64(browserWaitSpan)))
	return !c.now().Before(started.Add(wait))
}

func (c *Collector) Polled(ctx context.Context, account int64, sites []string) func() {
	if len(sites) == 0 || !c.browserOn(ctx, account) {
		return nil
	}
	own, err := c.ownSources(ctx, account)
	if err != nil {
		c.log.Warn("collect: browser sources", "error", err)
		return nil
	}
	own = slices.DeleteFunc(own, func(s sourceRow) bool { return !s.enabled || !slices.Contains(sites, fetch.Origin(s.url)) })
	if len(own) == 0 {
		return nil
	}
	params, _ := json.Marshal(browserJob{Account: account})
	return func() {
		for _, s := range own {
			if !c.blockedForServer(s.key) || !c.browserDue(s.key) {
				continue
			}
			if _, err := c.runner.Enqueue(runner.Spec{Kind: KindBrowser, Subject: s.key, Params: params}); err != nil {
				c.log.Warn("collect: browser read not queued", "key", s.key, "error", err)
			}
		}
	}
}

func (c *Collector) runBrowser(ctx context.Context, j *runner.Job) error {
	var p browserJob
	if err := json.Unmarshal(j.Params, &p); err != nil || c.Browser == nil {
		return nil
	}
	own, err := c.ownSources(ctx, p.Account)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(own, func(s sourceRow) bool { return s.key == j.Subject && s.enabled })
	if i < 0 {
		return nil
	}
	s := own[i]
	j.Progress(0, 1, displayName(s))
	f := fetch.NewBrowserFetcher(fetch.Origin(s.url), c.Browser.Pages(p.Account), c.fetcher)
	seen := &seenSet{urls: make(map[string]bool)}
	read := c.readSource(ctx, j.ID, s, f, c.oldest(), seen, true)
	j.Progress(1, 1, "")
	if ctx.Err() != nil {
		return nil
	}
	c.linkLaterSources(ctx, seen)
	if read.whole {
		if err := c.catalog.MarkMissed(ctx, []string{s.key}, seen.urls); err != nil {
			c.log.Warn("collect: mark missed", "error", err)
		}
	}
	if read.changed > 0 {
		if err := c.catalog.OptimizeIndex(ctx); err != nil {
			c.log.Warn("collect: optimize index", "error", err)
		}
	}
	return nil
}

func (c *Collector) browserStatus(account int64, key string) *SourceStatus {
	text := readInBrowser
	var attention bool
	if st := statusOf(c.querySourceRuns(key, true), c.now()); st != nil {
		if st.Text != "" {
			text += " · " + st.Text
		}
		attention = st.Attention
	}
	if !c.Browser.Present(account) {
		text += " · " + waitingForChrome
	}
	return &SourceStatus{Text: text, Attention: attention}
}
