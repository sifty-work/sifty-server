package models

import (
	"context"
	"crypto/rand"
	"sync"
	"time"
)

const (
	relayPresence   = time.Minute
	relayTakeJob    = 35 * time.Second
	relayTakeUser   = 20 * time.Second
	relayAnswerJob  = 5 * time.Minute
	relayAnswerUser = 55 * time.Second
)

const (
	KeyNone    = "none"
	KeyWorking = "working"
	KeyRefused = "refused"
	KeyWaiting = "waiting"

	KeyHoldFor = 10 * time.Minute

	FailRefused = "refused"
	FailLimit   = "limit"
	FailFailed  = "failed"
)

type RelayTask struct {
	ID          string         `json:"id"`
	Type        string         `json:"type"`
	Prompt      string         `json:"prompt"`
	Schema      map[string]any `json:"schema,omitempty"`
	Temperature *float64       `json:"temperature,omitempty"`
	Think       string         `json:"think,omitempty"`
	Kind        string         `json:"kind"`
	Provider    string         `json:"provider"`
	Model       string         `json:"model"`
}

type RelayAnswer struct {
	Text      string
	InTokens  int
	OutTokens int
	Failure   string
}

type Relay struct {
	now   func() time.Time
	after func(time.Duration) <-chan time.Time

	mu     sync.Mutex
	seen   map[int64]time.Time
	calls  []*relayCall
	parked chan struct{}
}

type relayCall struct {
	account  int64
	task     RelayTask
	handed   bool
	handedAt time.Time
	taken    chan struct{}
	reply    chan RelayAnswer
}

func newRelay(now func() time.Time) *Relay {
	return &Relay{now: now, after: time.After, seen: map[int64]time.Time{}, parked: make(chan struct{})}
}

func (r *Relay) Present(account int64) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	at, ok := r.seen[account]
	return ok && r.now().Sub(at) < relayPresence
}

func (r *Relay) Take(ctx context.Context, account int64, wait time.Duration) (RelayTask, bool) {
	timeout := r.after(wait)
	for {
		r.mu.Lock()
		r.seen[account] = r.now()
		for _, c := range r.calls {
			if c.account == account && !c.handed {
				c.handed, c.handedAt = true, r.now()
				close(c.taken)
				r.mu.Unlock()
				return c.task, true
			}
		}
		parked := r.parked
		r.mu.Unlock()
		select {
		case <-parked:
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

func (r *Relay) Answer(account int64, id string, a RelayAnswer) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, c := range r.calls {
		if c.task.ID == id && c.account == account && c.handed {
			r.remove(c)
			c.reply <- a
			return true
		}
	}
	return false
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

func (r *Relay) park(account int64, task RelayTask) *relayCall {
	task.ID, task.Type = rand.Text(), "model"
	c := &relayCall{account: account, task: task, taken: make(chan struct{}), reply: make(chan RelayAnswer, 1)}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.calls = append(r.calls, c)
	close(r.parked)
	r.parked = make(chan struct{})
	return c
}

func (r *Relay) call(ctx context.Context, account int64, task RelayTask, background, asked bool) (Response, error) {
	start := r.now()
	if !asked && !r.Present(account) {
		return Response{}, WaitError{RetryAfter: start.Add(relayPresence), Job: true}
	}
	c := r.park(account, task)
	takeWithin := relayTakeUser
	if !asked {
		takeWithin = relayTakeJob
	}
	select {
	case <-c.taken:
	case <-ctx.Done():
		r.drop(c)
		return Response{}, ctx.Err()
	case <-r.after(max(0, start.Add(takeWithin).Sub(r.now()))):
		if r.unpark(c) {
			if asked {
				return Response{}, ErrNoBrowser
			}
			return Response{}, WaitError{RetryAfter: r.now().Add(relayPresence), Job: true}
		}
	}
	answerBy := start.Add(relayAnswerUser)
	if background {
		answerBy = c.handedAt.Add(relayAnswerJob)
	}
	select {
	case a := <-c.reply:
		return a.result(background, r.now())
	case <-ctx.Done():
		r.drop(c)
		return Response{}, ctx.Err()
	case <-r.after(max(0, answerBy.Sub(r.now()))):
		r.drop(c)
		select {
		case a := <-c.reply:
			return a.result(background, r.now())
		default:
			return Response{}, ErrBrowserSilent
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
