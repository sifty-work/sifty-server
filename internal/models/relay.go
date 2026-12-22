package models

import (
	"context"
	"crypto/rand"
	mrand "math/rand/v2"
	"slices"
	"sync"
	"time"

	"github.com/sifty-works/sifty-server/internal/fetch"
)

const (
	relayPresence   = time.Minute
	relayTakeJob    = 35 * time.Second
	relayTakeUser   = 20 * time.Second
	relayAnswerJob  = 5 * time.Minute
	relayAnswerUser = 55 * time.Second
	relayPageGap    = 3 * time.Second
	relayPageJitter = 3 * time.Second
	relayRecheck    = time.Second
)

const (
	KeyNone    = "none"
	KeyWorking = "working"
	KeyRefused = "refused"
	KeyWaiting = "waiting"
	KeyQuota   = "quota"

	KeyHoldFor = 10 * time.Minute

	FailRefused = "refused"
	FailLimit   = "limit"
	FailFailed  = "failed"
)

const (
	TaskModel  = "model"
	TaskSearch = "search"
	TaskPage   = "page"
)

type RelayTask struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Prompt      string         `json:"prompt,omitempty"`
	Schema      map[string]any `json:"schema,omitempty"`
	Temperature *float64       `json:"temperature,omitempty"`
	Think       string         `json:"think,omitempty"`
	Kind        string         `json:"kind,omitempty"`
	Provider    string         `json:"provider"`
	Model       string         `json:"model,omitempty"`
	Query       string         `json:"query,omitempty"`
	URL         string         `json:"url,omitempty"`
}

type SearchHit struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type RelayAnswer struct {
	Text      string
	InTokens  int
	OutTokens int
	Failure   string
	Results   []SearchHit

	Status      int
	ContentType string
	URL         string
	RetryAfter  string
	Body        []byte
}

type Relay struct {
	now   func() time.Time
	after func(time.Duration) <-chan time.Time

	mu     sync.Mutex
	seen   map[int64]time.Time
	calls  []*relayCall
	parked chan struct{}
	ready  map[string]time.Time
}

type relayCall struct {
	account  int64
	site     string
	task     RelayTask
	handed   bool
	handedAt time.Time
	taken    chan struct{}
	reply    chan RelayAnswer
}

func newRelay(now func() time.Time) *Relay {
	return &Relay{now: now, after: time.After, seen: map[int64]time.Time{}, parked: make(chan struct{}), ready: map[string]time.Time{}}
}

func (r *Relay) Present(account int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.seen[account]
	return ok && r.now().Sub(at) < relayPresence
}

func (r *Relay) Take(ctx context.Context, account int64, wait time.Duration, sites []string) (RelayTask, bool) {
	timeout := r.after(wait)
	for {
		r.mu.Lock()
		r.seen[account] = r.now()
		recheck := false
		for _, c := range r.calls {
			if c.account != account || c.handed {
				continue
			}
			if c.task.Type == TaskPage && (!slices.Contains(sites, c.site) || r.siteBusy(c.site) || r.siteWait(c.site) > 0) {
				recheck = recheck || slices.Contains(sites, c.site)
				continue
			}
			c.handed, c.handedAt = true, r.now()
			close(c.taken)
			r.mu.Unlock()
			return c.task, true
		}
		parked := r.parked
		r.mu.Unlock()
		var tick <-chan time.Time
		if recheck {
			tick = r.after(relayRecheck)
		}
		select {
		case <-parked:
		case <-tick:
		case <-timeout:
			r.mu.Lock()
			r.seen[account] = r.now()
			r.mu.Unlock()
			return RelayTask{}, false
		case <-ctx.Done():
			return RelayTask{}, false
		}
	}
}

func (r *Relay) siteBusy(site string) bool {
	return slices.ContainsFunc(r.calls, func(c *relayCall) bool { return c.task.Type == TaskPage && c.handed && c.site == site })
}

func (r *Relay) siteHeld(c *relayCall) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return !c.handed && (r.siteBusy(c.site) || r.siteWait(c.site) > 0)
}

func (r *Relay) siteWait(site string) time.Duration {
	return max(r.ready[site].Sub(r.now()), 0)
}

func (r *Relay) Answer(account int64, id string, a RelayAnswer) (taskType string, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if c.task.ID == id && c.account == account && c.handed {
			r.remove(c)
			if c.task.Type == TaskPage {
				gap := relayPageGap + mrand.N(relayPageJitter)
				r.ready[c.site] = r.now().Add(max(gap, fetch.RetryAfter(a.RetryAfter, r.now())))
			}
			c.reply <- a
			return c.task.Type, true
		}
	}
	return "", false
}

func (r *Relay) remove(c *relayCall) {
	for i, o := range r.calls {
		if o == c {
			r.calls = append(r.calls[:i], r.calls[i+1:]...)
			return
		}
	}
}

func (r *Relay) drop(c *relayCall) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.remove(c)
}

func (r *Relay) unpark(c *relayCall) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if c.handed {
		return false
	}
	r.remove(c)
	return true
}

func (r *Relay) park(account int64, taskType string, task RelayTask, site string) *relayCall {
	task.ID, task.Type = rand.Text(), taskType
	c := &relayCall{account: account, site: site, task: task, taken: make(chan struct{}), reply: make(chan RelayAnswer, 1)}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
	close(r.parked)
	r.parked = make(chan struct{})
	return c
}

func (r *Relay) call(ctx context.Context, account int64, task RelayTask, background, asked, jobLimit bool) (Response, error) {
	a, err := r.hand(ctx, account, TaskModel, task, jobLimit, asked)
	if err != nil {
		return Response{}, err
	}
	return a.result(background, r.now())
}

func (r *Relay) hand(ctx context.Context, account int64, taskType string, task RelayTask, jobLimit, asked bool) (RelayAnswer, error) {
	start := r.now()
	reason := ""
	if taskType == TaskSearch {
		reason = SearchWaitText
	}
	if !asked && !r.Present(account) {
		return RelayAnswer{}, WaitError{RetryAfter: start.Add(relayPresence), Job: true, Reason: reason}
	}
	c := r.park(account, taskType, task, "")
	takeWithin := relayTakeUser
	if !asked {
		takeWithin = relayTakeJob
	}
	select {
	case <-c.taken:
	case <-ctx.Done():
		r.drop(c)
		return RelayAnswer{}, ctx.Err()
	case <-r.after(max(0, start.Add(takeWithin).Sub(r.now()))):
		if r.unpark(c) {
			if asked {
				return RelayAnswer{}, ErrNoBrowser
			}
			return RelayAnswer{}, WaitError{RetryAfter: r.now().Add(relayPresence), Job: true, Reason: reason}
		}
	}
	answerBy := start.Add(relayAnswerUser)
	if jobLimit {
		answerBy = c.handedAt.Add(relayAnswerJob)
	}
	select {
	case a := <-c.reply:
		return a, nil
	case <-ctx.Done():
		r.drop(c)
		return RelayAnswer{}, ctx.Err()
	case <-r.after(max(0, answerBy.Sub(r.now()))):
		r.drop(c)
		select {
		case a := <-c.reply:
			return a, nil
		default:
			return RelayAnswer{}, ErrBrowserSilent
		}
	}
}

func (r *Relay) Page(ctx context.Context, account int64, site, address string) (RelayAnswer, error) {
	c := r.park(account, TaskPage, RelayTask{URL: address}, site)
	deadline := r.now().Add(relayTakeJob)
	for taken := false; !taken; {
		select {
		case <-c.taken:
			taken = true
		case <-ctx.Done():
			r.drop(c)
			return RelayAnswer{}, ctx.Err()
		case <-r.after(relayRecheck):
			if r.siteHeld(c) {
				deadline = r.now().Add(relayTakeJob)
				continue
			}
			if r.now().Before(deadline) {
				continue
			}
			if r.unpark(c) {
				return RelayAnswer{}, ErrNoBrowser
			}
			taken = true
		}
	}
	select {
	case a := <-c.reply:
		return a, nil
	case <-ctx.Done():
		r.drop(c)
		return RelayAnswer{}, ctx.Err()
	case <-r.after(relayAnswerJob):
		r.drop(c)
		select {
		case a := <-c.reply:
			return a, nil
		default:
			return RelayAnswer{}, ErrBrowserSilent
		}
	}
}

func (a RelayAnswer) result(background bool, now time.Time) (Response, error) {
	switch {
	case a.Failure == "":
		return Response{Text: a.Text, InTokens: a.InTokens, OutTokens: a.OutTokens}, nil
	case background && a.Failure == FailRefused:
		return Response{}, WaitError{RetryAfter: now.Add(providerRetryDelay), Job: true}
	case background && a.Failure == FailLimit:
		return Response{}, WaitError{RetryAfter: now.Add(KeyHoldFor), Job: true}
	}
	return Response{}, ErrProviderUnavailable
}

func (a RelayAnswer) hits(provider string) ([]SearchHit, error) {
	switch a.Failure {
	case "":
		return a.Results, nil
	case FailLimit:
		return nil, OwnQuotaError{Provider: provider}
	case FailRefused:
		return nil, ErrSearchKeyRefused
	}
	return nil, ErrProviderUnavailable
}
