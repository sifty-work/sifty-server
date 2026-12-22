package models

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
)

type Gate struct {
	db      *db.DB
	store   *config.Store
	offline bool
	secrets *Secrets
	logger  *slog.Logger
	now     func() time.Time

	mu      sync.Mutex
	entries map[string]*providerEntry
	choices AccountChoices
	relay   *Relay

	lastUser atomic.Int64
}

type AccountChoice struct {
	Provider      string
	ModelCheck    string
	ModelAnswers  string
	AllowPaidBulk bool
	DailyLimit    int
	KeyState      string
	KeyAt         time.Time
}

type AccountChoices interface {
	Choice(ctx context.Context, account int64) (AccountChoice, error)
}

const userQuiet = 2 * time.Minute

type providerEntry struct {
	model    Model
	mu       chan struct{}
	waitUser int32

	stateMu         sync.RWMutex
	state           string
	stateErr        error
	stateAt         time.Time
	requestFailures int
	loading         bool
	loadStart       time.Time
	loadModel       string
	loaded          bool
}

func newEntry(m Model, modelName string) *providerEntry {
	ch := make(chan struct{}, 1)
	ch <- struct{}{}
	return &providerEntry{model: m, mu: ch, loadModel: modelName}
}

const providerRetryDelay = 5 * time.Minute
const requestFailuresBeforeHold = 3

func NewGate(database *db.DB, store *config.Store, offline bool, secrets *Secrets, logger *slog.Logger) *Gate {
	if secrets == nil {
		secrets = &Secrets{values: map[string]string{}}
	}
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	g := &Gate{db: database, store: store, offline: offline, secrets: secrets, logger: logger, now: time.Now, entries: map[string]*providerEntry{}}
	g.relay = newRelay(func() time.Time { return g.now() })
	return g
}

func (g *Gate) Relay() *Relay { return g.relay }

func (g *Gate) UseAccounts(c AccountChoices) { g.choices = c }

func (g *Gate) UseClock(now func() time.Time, after func(time.Duration) <-chan time.Time) {
	g.now, g.relay.after = now, after
}

func (g *Gate) accountChoice(ctx context.Context, account int64) (AccountChoice, error) {
	if g.choices == nil {
		return AccountChoice{}, nil
	}
	return g.choices.Choice(ctx, account)
}

func (g *Gate) accountEntry(account int64) *providerEntry {
	g.mu.Lock()
	defer g.mu.Unlock()
	name := "account:" + strconv.FormatInt(account, 10)
	if e, ok := g.entries[name]; ok {
		return e
	}
	e := newEntry(nil, "")
	g.entries[name] = e
	return e
}

func (g *Gate) Ready(work string) error {
	cfg := g.store.Get()
	switch {
	case g.offline:
		return Tell(ErrOffline, work, "")
	case cfg.WorkProviderFor(work) == "":
		return Tell(ErrNoProvider, work, "")
	}
	return nil
}

func (g *Gate) For(kind, class string, vacancy ...int64) Model {
	c := &gatedCall{gate: g, kind: kind, background: class == "background" || class == "idle" || class == "asked", idle: class == "idle", asked: class == "asked", started: class == "started"}
	if len(vacancy) > 0 {
		c.vacancyID = sql.NullInt64{Int64: vacancy[0], Valid: true}
	}
	return c
}

const NoKeyText = "Add your key in Settings › Models."

func (g *Gate) ForAccount(kind, class string, account int64, vacancy ...int64) Model {
	if account == 0 {
		return forbiddenCall{}
	}
	c := g.For(kind, class, vacancy...).(*gatedCall)
	c.account = account
	return c
}

type forbiddenCall struct{}

func (forbiddenCall) Complete(context.Context, Request) (Response, error) {
	return Response{}, apperr.Forbidden{Message: NoKeyText}
}

type gatedCall struct {
	gate       *Gate
	kind       string
	background bool
	idle       bool
	asked      bool
	started    bool
	vacancyID  sql.NullInt64
	account    int64
}

type route struct {
	provider string
	model    string
	paid     bool
	bulkOK   bool
	limit    int
	entry    func() (*providerEntry, error)
	hold     func(e *providerEntry, now time.Time) (Hold, bool)
}

func answersWork(kind string) bool { return kind == "preparation" || kind == "rewriting" }

func (c *gatedCall) route(ctx context.Context) (route, error) {
	g := c.gate
	if c.account != 0 {
		ch, err := g.accountChoice(ctx, c.account)
		if err != nil {
			return route{}, err
		}
		if ch.Provider == "" || ch.KeyState == "" || ch.KeyState == KeyNone {
			return route{}, apperr.Forbidden{Message: NoKeyText}
		}
		model := ch.ModelCheck
		if answersWork(c.kind) {
			model = ch.ModelAnswers
		}
		if model == "" {
			for _, p := range config.AccountProviders {
				if p.Name == ch.Provider && len(p.Models) > 0 {
					model = p.Models[0].Name
				}
			}
		}
		return route{provider: ch.Provider, model: model, paid: true, bulkOK: ch.AllowPaidBulk, limit: ch.DailyLimit,
			entry: func() (*providerEntry, error) { return g.accountEntry(c.account), nil },
			hold: func(_ *providerEntry, now time.Time) (Hold, bool) {
				switch ch.KeyState {
				case KeyRefused:
					return Hold{Until: now.Add(providerRetryDelay)}, true
				case KeyWaiting:
					return Hold{Until: ch.KeyAt.Add(KeyHoldFor)}, true
				}
				return Hold{}, false
			}}, nil
	}
	cfg := g.store.Get()
	name := cfg.WorkProviderFor(c.kind)
	if name == "" {
		return route{}, fmt.Errorf("%w for %s", ErrNoProvider, c.kind)
	}
	pc, ok := cfg.Providers[name]
	if !ok {
		return route{}, fmt.Errorf("provider %q not found", name)
	}
	return route{provider: name, model: pc.Model, paid: pc.Cost == "paid", bulkOK: cfg.AllowPaidBulk, limit: cfg.DailyModelLimit,
		entry: func() (*providerEntry, error) { return g.getEntry(name, pc) },
		hold:  (*providerEntry).hold}, nil
}

func (c *gatedCall) Complete(ctx context.Context, r Request) (Response, error) {
	if c.gate.offline {
		return Response{}, ErrOffline
	}
	rt, err := c.route(ctx)
	if err != nil {
		return Response{}, err
	}

	if c.background && rt.paid && !rt.bulkOK {
		return Response{}, ErrBulkOnPaid
	}

	entry, err := rt.entry()
	if err != nil {
		return Response{}, err
	}

	if err := c.gate.admit(ctx, c.background, c.account, rt.limit); err != nil {
		return Response{}, err
	}

	if c.background {
		if c.idle {
			if until := time.Unix(0, c.gate.lastUser.Load()).Add(userQuiet); c.gate.now().Before(until) {
				return Response{}, WaitError{RetryAfter: until}
			}
		}
		if atomic.LoadInt32(&entry.waitUser) > 0 {
			return Response{}, WaitError{RetryAfter: time.Now().Add(5 * time.Second), Job: c.account != 0}
		}
		select {
		case <-entry.mu:
		default:
			return Response{}, WaitError{RetryAfter: time.Now().Add(5 * time.Second), Job: c.account != 0}
		}
	} else {
		atomic.AddInt32(&entry.waitUser, 1)
		select {
		case <-entry.mu:
			atomic.AddInt32(&entry.waitUser, -1)
		case <-ctx.Done():
			atomic.AddInt32(&entry.waitUser, -1)
			return Response{}, ctx.Err()
		}
	}
	defer func() {
		if !c.background && c.account == 0 {
			c.gate.lastUser.Store(c.gate.now().UnixNano())
		}
		entry.mu <- struct{}{}
	}()

	if c.background {
		if h, held := rt.hold(entry, c.gate.now()); held {
			return Response{}, WaitError{RetryAfter: h.Until, Job: c.account != 0}
		}
	}

	account := sql.NullInt64{Int64: c.account, Valid: c.account != 0}
	start := time.Now()
	entry, err = c.gate.loadIfNeeded(ctx, entry)
	if err != nil {
		failure := c.gate.updateState(entry, err)
		c.gate.journal(ctx, c.kind, rt.provider, rt.model, c.background, len(r.Prompt), 0, 0, 0, int(time.Since(start).Milliseconds()), err.Error(), c.vacancyID, account)
		return Response{}, failure
	}

	var resp Response
	var callErr, failure error
	if c.account != 0 {
		resp, callErr = c.gate.relay.call(ctx, c.account, c.task(rt, r), c.background, !c.background || c.asked, c.background || c.started)
		failure = callErr
	} else {
		resp, callErr = entry.model.Complete(ctx, r)
		failure = c.gate.updateState(entry, callErr)
	}
	dur := time.Since(start)

	var wait WaitError
	if errors.As(callErr, &wait) {
		return resp, failure
	}
	outcome := "ok"
	if callErr != nil {
		outcome = callErr.Error()
	}
	c.gate.journal(ctx, c.kind, rt.provider, rt.model, c.background,
		len(r.Prompt), resp.InTokens, len(resp.Text), resp.OutTokens,
		int(dur.Milliseconds()), outcome, c.vacancyID, account)
	return resp, failure
}

func (c *gatedCall) task(rt route, r Request) RelayTask {
	t := RelayTask{Prompt: r.Prompt, Temperature: r.Temperature, Think: r.Think, Kind: c.kind, Provider: rt.provider, Model: rt.model}
	if len(r.Schema) > 0 {
		json.Unmarshal(r.Schema, &t.Schema)
	}
	return t
}

func (g *Gate) admit(ctx context.Context, background bool, account int64, limit int) error {
	if !background {
		return nil
	}
	if account == 0 {
		if paused, err := g.IsPaused(ctx); err != nil || paused {
			return WaitError{RetryAfter: g.now().Add(providerRetryDelay)}
		}
	}
	until, reached, err := g.dailyLimit(ctx, limit, account)
	if err != nil {
		return WaitError{RetryAfter: g.now().Add(providerRetryDelay), Job: account != 0}
	}
	if reached {
		return WaitError{RetryAfter: until, Job: account != 0}
	}
	return nil
}

const SearchCap = 10

const CapText = "Today's 10 shared web searches are used. Add your own search key in the Sifty extension to search more."

const SharedQuotaText = "Web search: the shared search quota is used up for today"

type CapError struct{}

func (CapError) Error() string { return CapText }

func (g *Gate) SearchAllowed(ctx context.Context, class string, account int64) error {
	background := class == "background"
	if g.offline || g.db == nil || len(g.store.Get().WebSearch) == 0 {
		return nil
	}
	if err := g.admit(ctx, background, 0, g.store.Get().DailyModelLimit); err != nil || account == 0 {
		return err
	}
	start := time.Now().UTC().Truncate(24 * time.Hour)
	var n int
	if err := g.db.QueryRowContext(ctx, `SELECT count(*) FROM model_call WHERE kind='web_search' AND account=? AND created_at >= ?`, account, start.Format(time.RFC3339)).Scan(&n); err != nil {
		return err
	}
	switch {
	case n < SearchCap:
		return nil
	case background:
		return WaitError{RetryAfter: start.Add(24 * time.Hour), Job: true}
	}
	return CapError{}
}

func (g *Gate) SearchDone(ctx context.Context, class, provider string, account, vacancy int64) {
	g.journal(ctx, "web_search", provider, "", class == "background", 0, 0, 0, 0, 0, "counted", sql.NullInt64{Int64: vacancy, Valid: vacancy != 0}, sql.NullInt64{Int64: account, Valid: account != 0})
}

const OwnSearchKind = "own_web_search"

func (g *Gate) OwnSearch(ctx context.Context, class string, account, vacancy int64, provider, query string) ([]SearchHit, error) {
	background := class == "background"
	if background {
		choice, err := g.accountChoice(ctx, account)
		if err != nil {
			return nil, err
		}
		if err := g.admit(ctx, true, account, choice.DailyLimit); err != nil {
			return nil, err
		}
	}
	start := time.Now()
	answer, err := g.relay.hand(ctx, account, TaskSearch, RelayTask{Provider: provider, Query: query}, background, !background)
	var wait WaitError
	if errors.As(err, &wait) {
		return nil, err
	}
	var hits []SearchHit
	if err == nil {
		hits, err = answer.hits(provider)
	}
	outcome := "ok"
	if err != nil {
		outcome = err.Error()
	}
	g.journal(ctx, OwnSearchKind, provider, "", background, len(query), 0, 0, 0, int(time.Since(start).Milliseconds()), outcome,
		sql.NullInt64{Int64: vacancy, Valid: vacancy != 0}, sql.NullInt64{Int64: account, Valid: true})
	return hits, err
}

func (g *Gate) loadIfNeeded(ctx context.Context, e *providerEntry) (*providerEntry, error) {
	loader, ok := e.model.(interface{ Load(context.Context) error })
	if !ok || e.loaded {
		return e, nil
	}
	e.stateMu.Lock()
	e.loading = true
	e.loadStart = time.Now()
	e.stateMu.Unlock()
	err := loader.Load(ctx)
	e.stateMu.Lock()
	e.loading = false
	if err == nil {
		e.loaded = true
	}
	e.stateMu.Unlock()
	return e, err
}

type Hold struct {
	Until time.Time
	Why   error
}

func (e *providerEntry) hold(now time.Time) (Hold, bool) {
	e.stateMu.RLock()
	defer e.stateMu.RUnlock()
	if e.state == "" || e.state == "ok" {
		return Hold{}, false
	}
	until := e.stateAt.Add(providerRetryDelay)
	return Hold{Until: until, Why: e.stateErr}, now.Before(until)
}

func (g *Gate) updateState(e *providerEntry, err error) error {
	var re requestError
	isRequest := errors.As(err, &re)
	if errors.Is(err, context.Canceled) || errors.Is(err, ErrPromptTooLong) {
		return err
	}
	e.stateMu.Lock()
	defer e.stateMu.Unlock()
	switch {
	case err == nil:
		e.state = "ok"
		e.stateErr = nil
		e.requestFailures = 0
	case isRequest:
		e.requestFailures++
		if e.requestFailures >= requestFailuresBeforeHold {
			e.state = err.Error()
			e.stateErr = fmt.Errorf("%w: %w", ErrUnusableAnswers, err)
			e.stateAt = g.now()
		}
	default:
		e.state = err.Error()
		e.stateAt = g.now()
		e.stateErr = fmt.Errorf("%w: %w", ErrProviderUnavailable, err)
		return e.stateErr
	}
	return err
}

func (g *Gate) Held(provider string) (Hold, bool) {
	g.mu.Lock()
	e, ok := g.entries[provider]
	g.mu.Unlock()
	if !ok {
		return Hold{}, false
	}
	return e.hold(g.now())
}

func (g *Gate) DailyLimitUntil(ctx context.Context) (time.Time, bool, error) {
	return g.dailyLimit(ctx, g.store.Get().DailyModelLimit, 0)
}

func (g *Gate) dailyLimit(ctx context.Context, limit int, account int64) (time.Time, bool, error) {
	if limit <= 0 {
		return time.Time{}, false, nil
	}
	n, err := countTodayCalls(ctx, g.db, account)
	if err != nil {
		return time.Time{}, false, err
	}
	next := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	return next, n >= limit, nil
}

func (g *Gate) Check(ctx context.Context, name string) (string, error) {
	if g.offline {
		return "Offline", nil
	}
	cfg := g.store.Get()
	pc, ok := cfg.Providers[name]
	if !ok {
		return "", fmt.Errorf("provider %q not found", name)
	}
	entry, err := g.getEntry(name, pc)
	if err != nil {
		return err.Error(), err
	}
	atomic.AddInt32(&entry.waitUser, 1)
	select {
	case <-entry.mu:
		atomic.AddInt32(&entry.waitUser, -1)
	case <-ctx.Done():
		atomic.AddInt32(&entry.waitUser, -1)
		return "", ctx.Err()
	}
	defer func() { entry.mu <- struct{}{} }()
	start := time.Now()
	entry, err = g.loadIfNeeded(ctx, entry)
	if err != nil {
		g.updateState(entry, err)
		g.journal(ctx, "check", name, pc.Model, false, 0, 0, 0, 0, int(time.Since(start).Milliseconds()), err.Error(), sql.NullInt64{}, sql.NullInt64{})
		return err.Error(), err
	}
	const checkPrompt = "Reply with the single word: OK"
	resp, callErr := entry.model.Complete(ctx, Request{Prompt: checkPrompt})
	dur := time.Since(start)
	g.updateState(entry, callErr)
	outcome := "ok"
	if callErr != nil {
		outcome = callErr.Error()
	}
	g.journal(ctx, "check", name, pc.Model, false, len(checkPrompt), resp.InTokens, len(resp.Text), resp.OutTokens, int(dur.Milliseconds()), outcome, sql.NullInt64{}, sql.NullInt64{})
	if callErr != nil {
		return callErr.Error(), callErr
	}
	return "ok", nil
}

func (g *Gate) getEntry(name string, pc config.ProviderConfig) (*providerEntry, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if e, ok := g.entries[name]; ok {
		return e, nil
	}
	ctor, ok := adapters[pc.Type]
	if !ok {
		return nil, fmt.Errorf("unknown provider type %q", pc.Type)
	}
	m, err := ctor(pc.Endpoint, pc.Model, pc.KeyEnv, int(time.Duration(pc.Timeout).Milliseconds()), pc.Context, g.secrets.Snapshot())
	if err != nil {
		return nil, err
	}
	e := newEntry(m, pc.Model)
	g.entries[name] = e
	return e, nil
}

func (g *Gate) Secrets() *Secrets { return g.secrets }

func (g *Gate) forgetChanged(old, cur map[string]config.ProviderConfig) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for name, pc := range old {
		if cur[name] != pc {
			delete(g.entries, name)
		}
	}
}

func (g *Gate) Status() *ModelsStatus {
	cfg := g.store.Get()
	providers := make(map[string]ProviderState, len(cfg.Providers))
	g.mu.Lock()
	for name := range cfg.Providers {
		e, ok := g.entries[name]
		if !ok {
			providers[name] = ProviderState{State: ""}
			continue
		}
		e.stateMu.RLock()
		ps := ProviderState{State: e.state}
		if e.loading {
			ps.Loading = &LoadingInfo{Model: e.loadModel, StartedAt: e.loadStart.UTC().Format(time.RFC3339)}
		}
		e.stateMu.RUnlock()
		providers[name] = ps
	}
	g.mu.Unlock()
	paused, _ := g.IsPaused(context.Background())
	return &ModelsStatus{Providers: providers, Paused: paused}
}

func (g *Gate) Store() *config.Store { return g.store }

func (g *Gate) TodayBackgroundCalls(ctx context.Context) int {
	n, _ := countTodayCalls(ctx, g.db, 0)
	return n
}

func (g *Gate) TodayAccountCalls(ctx context.Context, account int64) int {
	n, _ := countTodayCalls(ctx, g.db, account)
	return n
}

func (g *Gate) IsPaused(ctx context.Context) (bool, error) {
	if g.db == nil {
		return false, nil
	}
	var v string
	err := g.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key='model_work_paused'`).Scan(&v)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return v == "true", err
}

func (g *Gate) SetPaused(ctx context.Context, paused bool) error {
	v := "false"
	if paused {
		v = "true"
	}
	_, err := g.db.ExecContext(ctx, `INSERT OR REPLACE INTO settings (key,value) VALUES ('model_work_paused',?)`, v)
	return err
}

func (g *Gate) Stop(ctx context.Context) {
	g.mu.Lock()
	entries := make(map[string]*providerEntry, len(g.entries))
	for k, v := range g.entries {
		entries[k] = v
	}
	g.mu.Unlock()
	for _, e := range entries {
		if u, ok := e.model.(interface{ Unload(context.Context) }); ok {
			u.Unload(ctx)
		}
	}
}

func countTodayCalls(ctx context.Context, database *db.DB, account int64) (int, error) {
	if database == nil {
		return 0, nil
	}
	today := time.Now().UTC().Format("2006-01-02")
	var n int
	err := database.QueryRowContext(ctx, `SELECT count(*) FROM model_call WHERE background = 1 AND created_at >= ?2 AND (CASE WHEN ?1 = 0 THEN account IS NULL OR kind = 'web_search' ELSE account = ?1 AND kind <> 'web_search' END)`, account, today+"T00:00:00Z").Scan(&n)
	return n, err
}

func PurgeCallsBefore(ctx context.Context, database *db.DB, cutoff time.Time) error {
	if _, err := database.ExecContext(ctx, `DELETE FROM model_call WHERE created_at < ?`, cutoff.Format(time.RFC3339)); err != nil {
		return fmt.Errorf("models: purge calls: %w", err)
	}
	return nil
}

func (g *Gate) journal(ctx context.Context, kind, provider, model string, background bool, charsIn, tokensIn, charsOut, tokensOut, durMS int, outcome string, vacancyID, account sql.NullInt64) {
	if g.db == nil {
		return
	}
	bg := 0
	if background {
		bg = 1
	}
	_, err := g.db.ExecContext(context.WithoutCancel(ctx), `INSERT INTO model_call (created_at,kind,background,provider,model,chars_in,tokens_in,chars_out,tokens_out,duration_ms,outcome,vacancy_id,account) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		time.Now().UTC().Format(time.RFC3339), kind, bg, provider, model, charsIn, tokensIn, charsOut, tokensOut, durMS, outcome, vacancyID, account,
	)
	if err != nil {
		g.logger.Error("model call not recorded", "kind", kind, "provider", provider, "err", err)
	}
}
