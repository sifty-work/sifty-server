package collect

import (
	"context"
	"errors"
	"net/url"
	"sync"
	"time"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/source"
)

func (c *Collector) nextRun(ctx context.Context, now time.Time) (time.Time, bool) {
	cfg := c.store.Get()
	if c.blocked || !cfg.Collection.Auto || c.runner.Paused(ctx) {
		return time.Time{}, false
	}
	if last, ok := c.runner.Last("collect"); ok {
		return last.Created.Add(time.Duration(cfg.Collection.Interval)), true
	}
	return now, true
}

func (c *Collector) scheduled(ctx context.Context, now time.Time) bool {
	at, ok := c.nextRun(ctx, now)
	return ok && !now.Before(at)
}

func (c *Collector) Ticker(ctx context.Context) {
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			if c.scheduled(ctx, now) {
				c.runner.Enqueue(runner.Spec{Kind: "collect"})
			}
			if c.OnTick != nil {
				c.OnTick(now)
			}
		}
	}
}

func (c *Collector) run(ctx context.Context, j *runner.Job) error {
	enabled, err := c.runSources(ctx)
	if err != nil {
		return err
	}

	j.Progress(0, len(enabled), "")
	if len(enabled) == 0 {
		return nil
	}

	type grp struct{ sources []sourceRow }
	var groups []grp
	groupIdx := make(map[string]int)
	for _, s := range enabled {
		u, err := url.Parse(s.url)
		if err != nil {
			continue
		}
		h := source.GroupKey(u)
		if i, ok := groupIdx[h]; ok {
			groups[i].sources = append(groups[i].sources, s)
		} else {
			groupIdx[h] = len(groups)
			groups = append(groups, grp{[]sourceRow{s}})
		}
	}

	oldest := c.oldest()
	seen := &seenSet{urls: make(map[string]bool)}
	var mu sync.Mutex
	var doneCount, failedCount, changed int
	var wholeRead []string

	var wg sync.WaitGroup
	for _, g := range groups {
		g := g
		wg.Add(1)
		go func() {
			defer wg.Done()
			rel, err := j.Lane(ctx, "net")
			if err != nil {
				return
			}
			defer rel()

			for _, s := range g.sources {
				if ctx.Err() != nil {
					return
				}

				mu.Lock()
				j.Progress(doneCount, len(enabled), displayName(s))
				mu.Unlock()

				read := c.readSource(ctx, j.ID, s, c.fetcher, oldest, seen, false)

				mu.Lock()
				if read.whole {
					wholeRead = append(wholeRead, s.key)
				}
				doneCount++
				changed += read.changed
				if read.failed {
					failedCount++
				}
				j.Progress(doneCount, len(enabled), "")
				mu.Unlock()
			}
		}()
	}
	wg.Wait()

	c.linkLaterSources(ctx, seen)

	if ctx.Err() == nil && len(wholeRead) > 0 {
		if err := c.catalog.MarkMissed(ctx, wholeRead, seen.urls); err != nil {
			c.log.Warn("collect: mark missed", "error", err)
		}
	}

	if changed > 0 {
		if err := c.catalog.OptimizeIndex(ctx); err != nil {
			c.log.Warn("collect: optimize index", "error", err)
		}
	}

	if failedCount > 0 && failedCount == len(enabled) {
		return ErrEverySourceFailed
	}
	return nil
}

func (c *Collector) oldest() time.Time {
	if m := c.store.Get().Collection.MaxAgeMonths; m > 0 {
		return c.now().AddDate(0, -m, 0)
	}
	return time.Time{}
}

type seenSet struct {
	mu    sync.Mutex
	urls  map[string]bool
	later []addressLink
}

type addressLink struct{ address, key string }

func (s *seenSet) first(address, key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.urls[address] {
		s.later = append(s.later, addressLink{address, key})
		return false
	}
	s.urls[address] = true
	return true
}

func (c *Collector) linkLaterSources(ctx context.Context, seen *seenSet) {
	for _, l := range seen.later {
		if err := c.catalog.LinkSource(ctx, l.address, l.key); err != nil {
			c.log.Warn("collect: link source", "url", l.address, "error", err)
		}
	}
}

type sourceRead struct {
	whole   bool
	failed  bool
	changed int
}

func (c *Collector) readSource(ctx context.Context, jobID int64, s sourceRow, f fetch.Fetcher, oldest time.Time, seen *seenSet, browser bool) sourceRead {
	key := s.key
	srcStarted := c.now()
	postings, listErr := c.listSource(ctx, s, f)

	var read sourceRead
	var cntNew, cntUpdated, cntUnchanged, cntRemoved, cntExcluded, cntRefused int
	if listErr == nil {
		for _, p := range postings {
			canon, err := listing.Canonical(p.URL)
			if err != nil {
				continue
			}
			if !seen.first(canon, key) {
				continue
			}
			k, knownErr := c.catalog.Known(ctx, p)
			if knownErr != nil {
				c.log.Warn("collect: known failed", "url", p.URL, "error", knownErr)
				continue
			}
			if k.Removed {
				cntRemoved++
				continue
			}
			if k.New && !p.Published.IsZero() && p.Published.Before(oldest) {
				continue
			}
			excluded := c.excluded(ctx, p)
			noCompany := p.Company == "" && (k.New || !k.HasCompany)
			if !excluded {
				askAgain := k.New || k.Requested.IsZero() || c.now().Sub(k.Requested) > 7*24*time.Hour
				needDetail := (p.Text == "" && (k.New || (!k.HasText && askAgain))) ||
					(noCompany && askAgain)
				if needDetail {
					p, excluded = c.addVacancyPage(ctx, p, s, f)
				}
			}
			if noCompany && p.Company == "" {
				if k.ID != 0 && p.Requested {
					if err := c.catalog.MarkRequested(ctx, k.ID, c.now()); err != nil {
						c.log.Warn("collect: mark requested", "url", p.URL, "error", err)
					}
				}
				if excluded {
					cntExcluded++
				} else {
					cntRefused++
				}
				continue
			}
			id, outcome, upsertErr := c.catalog.Upsert(ctx, p, key)
			if upsertErr != nil {
				c.log.Warn("collect: upsert failed", "url", p.URL, "error", upsertErr)
				continue
			}
			if outcome == catalog.OutcomeNew {
				if err := c.catalog.OwnSourcesOnly(ctx, id); err != nil {
					c.log.Warn("collect: own sources only", "url", p.URL, "error", err)
				}
			}
			if excluded {
				cntExcluded++
				continue
			}
			switch outcome {
			case catalog.OutcomeNew:
				cntNew++
			case catalog.OutcomeUpdated, catalog.OutcomeMerged:
				cntUpdated++
			case catalog.OutcomeUnchanged:
				cntUnchanged++
			case catalog.OutcomeTombstoned:
				cntRemoved++
			}
			if outcome != catalog.OutcomeTombstoned {
				c.mu.Lock()
				c.written++
				c.mu.Unlock()
			}
		}
	} else {
		c.log.Debug("collect: source failed", "key", key, "error", listErr)
		read.failed = true
	}
	read.whole = listErr == nil && source.ListsWhole(s.url)
	read.changed = cntNew + cntUpdated

	runStatus, errText := sourceRunStatus(listErr, len(postings))
	c.writeSourceRun(jobID, key, srcStarted, c.now(), runStatus, errText, browser,
		len(postings), cntNew, cntUpdated, cntUnchanged, cntExcluded, cntRemoved, cntRefused)
	return read
}

type everySourceFailed struct{}

func (everySourceFailed) Error() string { return "every source failed" }

func (everySourceFailed) Final() bool { return true }

func (everySourceFailed) Sentence() string { return "Every source failed" }

var ErrEverySourceFailed error = everySourceFailed{}

func (c *Collector) listSource(ctx context.Context, s sourceRow, f fetch.Fetcher) ([]listing.Posting, error) {
	u, _ := url.Parse(s.url)
	mod, site := source.For(u)
	site.Name = s.name
	return source.List(ctx, f, mod, site)
}

func (c *Collector) addVacancyPage(ctx context.Context, p listing.Posting, s sourceRow, f fetch.Fetcher) (listing.Posting, bool) {
	pu, _ := url.Parse(p.URL)
	if pu == nil {
		pu = &url.URL{}
	}
	_, pageSite := source.For(pu)
	pageSite.Name = s.name
	det, detErr := source.Detail(ctx, f, p, pageSite)
	switch {
	case detErr == nil:
		p = det
		p.Requested = true
	case errors.Is(detErr, fetch.ErrBlocked):
		p.TextState = listing.TextBlocked
		p.Requested = !errors.Is(detErr, fetch.ErrStillBlocked)
	case !errors.Is(detErr, fetch.ErrOffline) && !errors.Is(detErr, fetch.ErrRefused):
		p.Requested = true
	}
	return p, c.excluded(ctx, p)
}

func (c *Collector) excluded(ctx context.Context, p listing.Posting) bool {
	excl, err := c.catalog.Excluded(ctx, p.Title, p.Company, p.ApplyURL)
	if err != nil {
		c.log.Warn("collect: exclusion check", "error", err)
	}
	return excl
}
