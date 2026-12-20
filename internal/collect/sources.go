package collect

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/source"
)

type SourceStatus struct {
	Text      string `json:"text"`
	Attention bool   `json:"attention"`
}

type Source struct {
	Key     string        `json:"key"`
	Name    string        `json:"name"`
	URL     string        `json:"url"`
	Enabled bool          `json:"enabled"`
	Status  *SourceStatus `json:"status,omitempty"`
}

type SourcesResp struct {
	Sources      []Source `json:"sources"`
	Auto         bool     `json:"auto"`
	Interval     string   `json:"interval"`
	MaxAgeMonths *int     `json:"max_age_months"`
}

type addSourceReq struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type toggleSourceReq struct {
	Key     string `json:"key"`
	Enabled bool   `json:"enabled"`
}

type removeSourceReq struct {
	Key string `json:"key"`
}

type scheduleReq struct {
	Auto         bool     `json:"auto"`
	Interval     string   `json:"interval"`
	MaxAgeMonths *float64 `json:"max_age_months"`
}

type collectReq struct {
	Force bool `json:"force"`
}

const (
	maxSources    = 50
	notAJobSite   = "This doesn't look like a job site."
	sourceIsGone  = "This source is no longer in the list. Refresh the page."
	notAnAddress  = "Enter an http(s) address."
	nameTooLong   = "The name is at most 100 characters."
	maxNameLength = 100
	alreadyListed = "This source is already in the list."
)

var sourcesFull = fmt.Sprintf("You have %d sources, the most an account can have. Remove one to add another.", maxSources)

func sourceKey(rawURL string) (string, error) {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("url is not an absolute http or https address")
	}
	if u.User != nil {
		return "", fmt.Errorf("url must not contain credentials")
	}
	host := strings.TrimPrefix(strings.ToLower(u.Host), "www.")
	key := u.Scheme + "://" + host + strings.TrimRight(u.Path, "/")
	if u.RawQuery != "" {
		key += "?" + u.RawQuery
	}
	return key, nil
}

func (c *Collector) StatusFunc() func(context.Context) server.StatusExtra {
	return c.buildStatusExtra
}

func (c *Collector) SourceNames(ctx context.Context) map[string]string {
	own, err := c.ownSources(ctx, server.Account(ctx))
	if err != nil {
		c.log.Warn("collect: source names", "error", err)
	}
	names := make(map[string]string, len(own))
	for _, s := range own {
		names[s.key] = s.name
	}
	return names
}

func (c *Collector) buildStatusExtra(ctx context.Context) server.StatusExtra {
	var collecting *server.CollectProgress
	for _, j := range c.runner.Active("collect") {
		text := "Collecting…"
		if j.Total > 0 && j.Done < j.Total {
			text = fmt.Sprintf("Collecting… %d of %d sources", j.Done+1, j.Total)
		}
		collecting = &server.CollectProgress{Done: j.Done, Total: j.Total, Text: text}
		break
	}
	var lastRun *server.LastRun
	if j, ok := c.runner.Last("collect"); ok {
		switch j.State {
		case "done", "failed", "interrupted":
			msg := ""
			if j.State == "failed" {
				msg = j.Error
			}
			seen, stored := c.sourceRunTotals(j.ID)
			lastRun = &server.LastRun{
				State:    j.State,
				Finished: j.Updated.UTC().Format(time.RFC3339),
				Message:  msg,
				Seen:     seen,
				NewCount: stored,
			}
		}
	}
	c.mu.Lock()
	written := c.written
	c.mu.Unlock()

	own, err := c.ownSources(ctx, server.Account(ctx))
	if err != nil {
		c.log.Warn("collect: status sources", "error", err)
	}
	needsAttn := c.attentionSources()
	browserOn := c.browserOn(ctx, server.Account(ctx))
	var attentionCount int
	for _, s := range own {
		if s.enabled && needsAttn[readKey{s.key, browserOn && c.blockedForServer(s.key)}] {
			attentionCount++
		}
	}
	var attention *server.Attention
	if attentionCount > 0 {
		noun := "sources need"
		if attentionCount == 1 {
			noun = "source needs"
		}
		attention = &server.Attention{
			Count: attentionCount,
			Text:  strconv.Itoa(attentionCount) + " " + noun + " attention",
		}
	}

	var nextRun *string
	if at, ok := c.nextRun(ctx, c.now()); ok {
		s := at.UTC().Format(time.RFC3339)
		nextRun = &s
	}

	return server.StatusExtra{
		Collecting: collecting,
		LastRun:    lastRun,
		NextRun:    nextRun,
		Catalogue:  written,
		Attention:  attention,
	}
}

func (c *Collector) addSource(ctx context.Context, req addSourceReq) error {
	key, err := sourceKey(req.URL)
	if err != nil {
		return apperr.Invalid{Message: notAnAddress}
	}
	if utf8.RuneCountInString(req.Name) > maxNameLength {
		return apperr.Invalid{Message: nameTooLong}
	}
	account := server.Account(ctx)
	own, err := c.ownSources(ctx, account)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(own, func(s sourceRow) bool { return s.key == key }) {
		return apperr.Invalid{Message: alreadyListed}
	}
	if len(own) >= maxSources {
		return apperr.Invalid{Message: sourcesFull}
	}
	if looks, _ := source.JobSite(ctx, c.fetcher, req.URL); !looks {
		return apperr.Invalid{Message: notAJobSite}
	}
	return c.addOwnSource(ctx, account, sourceRow{key: key, name: req.Name, url: req.URL})
}

func (c *Collector) RegisterRoutes(mux *http.ServeMux) {
	server.Handle(mux, "GET /api/sources", c.log, func(r *http.Request, _ struct{}) (SourcesResp, error) {
		return c.buildSourcesResp(r.Context())
	})

	server.Handle(mux, "POST /api/sources", c.log, func(r *http.Request, req addSourceReq) (SourcesResp, error) {
		if err := c.addSource(r.Context(), req); err != nil {
			return SourcesResp{}, err
		}
		return c.buildSourcesResp(r.Context())
	})

	server.Handle(mux, "PATCH /api/sources", c.log, func(r *http.Request, req toggleSourceReq) (SourcesResp, error) {
		found, err := c.switchOwnSource(r.Context(), server.Account(r.Context()), req.Key, req.Enabled)
		if err == nil && !found {
			err = apperr.NotFound{Message: sourceIsGone}
		}
		if err != nil {
			return SourcesResp{}, err
		}
		return c.buildSourcesResp(r.Context())
	})

	server.Handle(mux, "DELETE /api/sources", c.log, func(r *http.Request, req removeSourceReq) (SourcesResp, error) {
		found, err := c.removeOwnSource(r.Context(), server.Account(r.Context()), req.Key)
		if err == nil && !found {
			err = apperr.NotFound{Message: sourceIsGone}
		}
		if err != nil {
			return SourcesResp{}, err
		}
		return c.buildSourcesResp(r.Context())
	})

	server.HandleAdmin(mux, "PUT /api/sources/schedule", c.log, func(r *http.Request, req scheduleReq) (SourcesResp, error) {
		d, err := time.ParseDuration(req.Interval)
		if err != nil {
			return SourcesResp{}, apperr.Invalid{Message: config.IntervalRefusal}
		}
		months, err := config.AgeLimit(req.MaxAgeMonths)
		if err != nil {
			return SourcesResp{}, apperr.Invalid{Message: err.Error()}
		}
		if err := c.store.Update(func(cfg *config.Config) error {
			cfg.Collection.Auto = req.Auto
			cfg.Collection.Interval = config.Duration(d)
			cfg.Collection.MaxAgeMonths = months
			return nil
		}); err != nil {
			return SourcesResp{}, err
		}
		return c.buildSourcesResp(r.Context())
	})

	server.Handle(mux, "POST /api/collection/start", c.log, func(r *http.Request, req collectReq) (server.StatusExtra, error) {
		if req.Force || c.scheduled(r.Context(), c.now()) {
			c.runner.Enqueue(runner.Spec{Kind: "collect"})
		}
		return c.buildStatusExtra(r.Context()), nil
	})
}

func (c *Collector) buildSourcesResp(ctx context.Context) (SourcesResp, error) {
	own, err := c.ownSources(ctx, server.Account(ctx))
	if err != nil {
		return SourcesResp{}, err
	}
	account := server.Account(ctx)
	browserOn := c.browserOn(ctx, account)
	sources := make([]Source, len(own))
	for i, s := range own {
		sources[i] = Source{
			Key:     s.key,
			Name:    displayName(s),
			URL:     s.url,
			Enabled: s.enabled,
			Status:  c.buildSourceStatus(account, browserOn, s.key),
		}
	}
	cfg := c.store.Get()
	var maxAge *int
	if m := cfg.Collection.MaxAgeMonths; m > 0 {
		maxAge = &m
	}
	return SourcesResp{
		Sources:      sources,
		Auto:         cfg.Collection.Auto,
		Interval:     cfg.Collection.Interval.String(),
		MaxAgeMonths: maxAge,
	}, nil
}

func displayName(s sourceRow) string {
	if s.name != "" {
		return s.name
	}
	if u, err := url.Parse(s.url); err == nil {
		return u.Host
	}
	return ""
}

func MoveSources(ctx context.Context, database *db.DB, f fetch.Fetcher, at time.Time, accounts []auth.Account, old []config.OldSource) error {
	var kept []sourceRow
	for _, o := range old {
		key, err := sourceKey(o.URL)
		if err != nil {
			continue
		}
		if looks, read := source.JobSite(ctx, f, o.URL); !looks && read {
			continue
		}
		kept = append(kept, sourceRow{key: key, name: o.Name, url: o.URL, enabled: o.Enabled})
	}
	return storeMoved(ctx, database, at, accounts, kept)
}

func (c *Collector) buildSourceStatus(account int64, browserOn bool, key string) *SourceStatus {
	if browserOn && c.blockedForServer(key) {
		return c.browserStatus(account, key)
	}
	return statusOf(c.querySourceRuns(key, false), c.now())
}

func statusOf(history []sourceRunRec, now time.Time) *SourceStatus {
	if len(history) == 0 {
		return nil
	}
	last := history[0]

	var lastSuccess *sourceRunRec
	for i := range history {
		if history[i].status == "ok" {
			lastSuccess = &history[i]
			break
		}
	}

	thirtyDaysAgo := now.Add(-30 * 24 * time.Hour)
	firstOld := !history[len(history)-1].started.After(thirtyDaysAgo)
	noRecentVacancies := true
	for _, r := range history {
		if !r.started.Before(thirtyDaysAgo) && r.status == "ok" {
			noRecentVacancies = false
			break
		}
	}

	var text string
	switch {
	case last.status == "error":
		text = last.errText
		if lastSuccess != nil {
			text += " · last success " + lastSuccess.started.Local().Format("2 Jan 15:04")
		}
	case firstOld && noRecentVacancies:
		text = "No vacancies in 30 days"
	case lastSuccess != nil:
		text = "Last success " + lastSuccess.started.Local().Format("2 Jan 15:04") +
			" · " + strconv.Itoa(lastSuccess.found) + " seen · " +
			strconv.Itoa(lastSuccess.newCnt) + " new"
		if lastSuccess.refused > 0 {
			text += " · " + strconv.Itoa(lastSuccess.refused) + " without an employer"
		}
	}

	return &SourceStatus{Text: text, Attention: needsAttention(history)}
}
