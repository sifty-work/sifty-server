package models_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/models"
)

type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []fakeTimer
}

type fakeTimer struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock() *fakeClock { return &fakeClock{now: time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC)} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- c.now
		return ch
	}
	c.timers = append(c.timers, fakeTimer{c.now.Add(d), ch})
	return ch
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	kept := c.timers[:0]
	for _, t := range c.timers {
		if t.at.After(c.now) {
			kept = append(kept, t)
			continue
		}
		t.ch <- c.now
	}
	c.timers = kept
}

type fakeChoices map[int64]models.AccountChoice

func (f fakeChoices) Choice(_ context.Context, account int64) (models.AccountChoice, error) {
	return f[account], nil
}

func keyedAccount(bulk bool, limit int) models.AccountChoice {
	return models.AccountChoice{Provider: "anthropic", KeyState: models.KeyWorking, AllowPaidBulk: bulk, DailyLimit: limit}
}

func relayGate(t *testing.T, choices fakeChoices) *models.Gate {
	t.Helper()
	gate := models.NewGate(openTestDB(t), openTestStore(t, config.Defaults()), false, nil, nil)
	gate.UseAccounts(choices)
	t.Cleanup(func() { gate.Stop(context.Background()) })
	return gate
}

func browserAsks(gate *models.Gate, account int64) {
	gate.Relay().Take(context.Background(), account, 0, nil)
}

type ownResult struct {
	resp models.Response
	err  error
}

func startOwnCall(gate *models.Gate, class string, account int64) <-chan ownResult {
	done := make(chan ownResult, 1)
	go func() {
		resp, err := gate.ForAccount("reading", class, account).Complete(context.Background(), models.Request{Prompt: "p"})
		done <- ownResult{resp, err}
	}()
	return done
}

func handedTo(t *testing.T, gate *models.Gate, account int64) models.RelayTask {
	t.Helper()
	task, ok := gate.Relay().Take(context.Background(), account, 5*time.Second, nil)
	if !ok {
		t.Fatalf("no call was handed to the browser of account %d", account)
	}
	return task
}

func notHanded(t *testing.T, gate *models.Gate, account int64) {
	t.Helper()
	if task, ok := gate.Relay().Take(context.Background(), account, 0, nil); ok {
		t.Fatalf("a call (%s) was handed to the browser of account %d, want none", task.Kind, account)
	}
}

func finished(t *testing.T, done <-chan ownResult) ownResult {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("the call did not finish")
		return ownResult{}
	}
}

func answered(t *testing.T, gate *models.Gate, account int64, done <-chan ownResult) ownResult {
	t.Helper()
	task := handedTo(t, gate, account)
	if _, ok := gate.Relay().Answer(account, task.ID, models.RelayAnswer{Text: "fine"}); !ok {
		t.Fatalf("the answer to call %s was refused", task.ID)
	}
	return finished(t, done)
}

type searchOutcome struct {
	hits []models.SearchHit
	err  error
}

func startOwnSearch(gate *models.Gate, class string, account int64) <-chan searchOutcome {
	done := make(chan searchOutcome, 1)
	go func() {
		hits, err := gate.OwnSearch(context.Background(), class, account, 0, "tavily", "fernhill labs careers")
		done <- searchOutcome{hits, err}
	}()
	return done
}

func searchFinished(t *testing.T, done <-chan searchOutcome) searchOutcome {
	t.Helper()
	select {
	case r := <-done:
		return r
	case <-time.After(5 * time.Second):
		t.Fatal("the search did not finish")
		return searchOutcome{}
	}
}

func searchAnswered(t *testing.T, gate *models.Gate, account int64, done <-chan searchOutcome) searchOutcome {
	t.Helper()
	task := handedTo(t, gate, account)
	if task.Type != models.TaskSearch || task.Provider != "tavily" || task.Query != "fernhill labs careers" {
		t.Fatalf("the browser of account %d was handed %+v, want a search task naming only the provider and the query", account, task)
	}
	answer := models.RelayAnswer{Results: []models.SearchHit{{Title: "Fernhill Labs careers", URL: "https://careers.fernhilllabs.example/"}}}
	if _, ok := gate.Relay().Answer(account, task.ID, answer); !ok {
		t.Fatalf("the answer to search %s was refused", task.ID)
	}
	return searchFinished(t, done)
}

func jobOnly(err error) bool {
	var w models.WaitError
	return errors.As(err, &w) && w.OnlyThisJob()
}

func TestRelayWaitWithoutBrowserDelaysOnlyThatAccount(t *testing.T) {
	clock := newFakeClock()
	gate := relayGate(t, fakeChoices{1: keyedAccount(true, 0), 2: keyedAccount(true, 0)})
	gate.UseClock(clock.Now, clock.After)

	browserAsks(gate, 1)
	clock.Advance(61 * time.Second)
	browserAsks(gate, 2)

	waiting := startOwnCall(gate, "background", 1)
	if r := finished(t, waiting); !jobOnly(r.err) {
		t.Fatalf("a background call of the account whose browser stopped asking ended with %v, want a wait for that job only", r.err)
	}

	served := startOwnCall(gate, "background", 2)
	if r := answered(t, gate, 2, served); r.err != nil || r.resp.Text != "fine" {
		t.Fatalf("the other account's background call ended with %q, %v, want its answer", r.resp.Text, r.err)
	}

	t.Run("a background web search of the account whose browser stopped asking waits for that job only", func(t *testing.T) {
		r := searchFinished(t, startOwnSearch(gate, "background", 1))
		var told interface{ WaitSentence() string }
		if !jobOnly(r.err) || !errors.As(r.err, &told) || told.WaitSentence() != "Waiting for your browser to search the web" {
			t.Fatalf("a background search of the account whose browser stopped asking ended with %v, want a wait for that job only that says it waits for the browser to search the web", r.err)
		}
		if r := searchAnswered(t, gate, 2, startOwnSearch(gate, "background", 2)); r.err != nil || len(r.hits) != 1 {
			t.Fatalf("the other account's background search ended with %v, %v, want its results", r.hits, r.err)
		}
	})
}

func TestRelayCallWithNoAnswerFailsAfterFiveMinutes(t *testing.T) {
	clock := newFakeClock()
	gate := relayGate(t, fakeChoices{1: keyedAccount(true, 0)})
	gate.UseClock(clock.Now, clock.After)

	browserAsks(gate, 1)
	done := startOwnCall(gate, "background", 1)
	task := handedTo(t, gate, 1)

	clock.Advance(4*time.Minute + 59*time.Second)
	select {
	case r := <-done:
		t.Fatalf("the call ended after 4 minutes 59 seconds with %v, want it still waiting", r.err)
	case <-time.After(100 * time.Millisecond):
	}

	clock.Advance(time.Second)
	r := finished(t, done)
	var told interface{ Sentence() string }
	if !errors.As(r.err, &told) || told.Sentence() != "Your browser did not answer." {
		t.Fatalf("the call ended with %v after five minutes, want \"Your browser did not answer.\"", r.err)
	}
	if _, ok := gate.Relay().Answer(1, task.ID, models.RelayAnswer{Text: "late"}); ok {
		t.Error("a late answer was accepted, want it refused as for an unknown call")
	}
}
