package main

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/source"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

var boardRoots = map[string]string{
	"greenhouse": "https://boards.greenhouse.io/",
	"lever":      "https://jobs.lever.co/",
	"ashby":      "https://jobs.ashbyhq.com/",
}

var searchLimits = [2]time.Duration{60 * time.Second, 2 * time.Minute}

type browserSearch struct {
	source   modelSource
	class    string
	account  int64
	vacancy  int64
	provider string
}

func (b browserSearch) Search(ctx context.Context, q string) ([]websearch.Result, string, error) {
	hits, err := b.source.OwnSearch(ctx, b.class, b.account, b.vacancy, b.provider, q)
	var quota models.OwnQuotaError
	if errors.As(err, &quota) {
		err = websearch.QuotaError{Text: quota.Error()}
	}
	results := make([]websearch.Result, len(hits))
	for i, h := range hits {
		results[i] = websearch.Result{Title: h.Title, URL: h.URL}
	}
	return results, "", err
}

func searchChoice(database *db.DB, source modelSource, shared websearch.WebSearch, offline bool) func(context.Context, string, int64, int64) (websearch.WebSearch, bool, error) {
	return func(ctx context.Context, class string, account, vacancy int64) (websearch.WebSearch, bool, error) {
		if offline {
			return shared, false, nil
		}
		key, err := auth.ReadSearchKey(ctx, database, account)
		if err != nil || !key.Has() {
			return shared, false, err
		}
		return browserSearch{source, class, account, vacancy, key.Provider}, true, nil
	}
}

func newFinder(database *db.DB, fetcher fetch.Fetcher, search websearch.WebSearch, gate modelSource, offline bool, logger *slog.Logger) locate.Finder {
	return locate.Finder{Fetcher: fetcher, Boards: boardLists{fetcher}, Search: searchChoice(database, gate, search, offline), Model: gate.For, Check: gate.SearchAllowed, Record: gate.SearchDone, Log: logger}
}

type boardLists struct{ fetcher fetch.Fetcher }

func (b boardLists) Jobs(ctx context.Context, system, board string) ([]locate.Job, error) {
	root, ok := boardRoots[system]
	if !ok {
		return nil, nil
	}
	u, err := url.Parse(root + board)
	if err != nil {
		return nil, nil
	}
	mod, site := source.For(u)
	site.TitlesOnly = true
	postings, err := source.List(ctx, b.fetcher, mod, site)
	if errors.Is(err, source.ErrNothingRecognised) {
		return nil, fetch.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	jobs := make([]locate.Job, 0, len(postings))
	for _, p := range postings {
		address := p.ApplyURL
		if address == "" {
			address = p.URL
		}
		if _, canon, ok := source.Posting(address); ok {
			address = canon
		}
		jobs = append(jobs, locate.Job{Title: p.Title, Company: p.Company, URL: address})
	}
	return jobs, nil
}

func (b boardLists) HostJob(ctx context.Context, raw string) (string, error) {
	board, _, err := source.GreenhouseJob(ctx, b.fetcher, raw)
	return board, err
}

func (boardLists) Posting(raw string) (string, string, bool) { return source.Posting(raw) }

func (boardLists) Canonical(raw string) (string, error) { return listing.Canonical(raw) }

func (boardLists) Norm(s string) string { return strings.TrimSpace(listing.FTSNorm(s)) }

func (boardLists) Role(host string) string { return source.Role(host) }

func (boardLists) Links(b []byte, s string) (string, []string, string) { return source.PageLinks(b, s) }

func queueUnsearched(ctx context.Context, database *db.DB, r *runner.Runner, log *slog.Logger) {
	pending, err := locate.Unsearched(ctx, database, inbox.FirstShortlistsAsS)
	if err != nil {
		log.Warn("employer pages not queued", "err", err)
		return
	}
	for _, p := range pending {
		if listed, err := catalog.Listed(ctx, database, p.Vacancy); err != nil || !listed {
			if err != nil {
				log.Warn("employer page not queued", "vacancy", p.Vacancy, "err", err)
			}
			continue
		}
		if _, err := r.Enqueue(runner.Spec{Kind: locate.Kind, Subject: runner.JobSubject(p.Account, p.Vacancy), Priority: -1}); err != nil {
			log.Warn("employer page not queued", "vacancy", p.Vacancy, "err", err)
		}
	}
}
