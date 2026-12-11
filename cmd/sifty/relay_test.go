package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

type browser struct {
	f   modelsFix
	who *http.Cookie
}

func (b browser) poll(t *testing.T, wait int) (map[string]any, bool) {
	t.Helper()
	text, status := callAs(t, b.f.base, b.who, "GET", fmt.Sprintf("/api/extension/tasks?wait=%d", wait), nil)
	switch status {
	case 204:
		return nil, false
	case 200:
		var task map[string]any
		if err := json.Unmarshal([]byte(text), &task); err != nil {
			t.Fatalf("a task = %s: %v", text, err)
		}
		return task, true
	}
	t.Fatalf("GET /api/extension/tasks = %d %s, want a task or 204", status, text)
	return nil, false
}

func (b browser) answer(t *testing.T, task map[string]any, body map[string]any) int {
	t.Helper()
	_, status := callAs(t, b.f.base, b.who, "POST", fmt.Sprintf("/api/extension/tasks/%v", task["id"]), body)
	return status
}

func (b browser) setState(t *testing.T, state string) {
	t.Helper()
	if text, status := callAs(t, b.f.base, b.who, "POST", "/api/extension/model-key", map[string]any{"state": state}); status != 204 {
		t.Fatalf("POST /api/extension/model-key %s = %d %s, want 204", state, status, text)
	}
}

func (b browser) keyState(t *testing.T) string {
	t.Helper()
	text, status := callAs(t, b.f.base, b.who, "GET", "/api/extension/model-key", nil)
	var view struct{ Provider, KeyState string }
	if status != 200 || json.Unmarshal([]byte(text), &view) != nil {
		t.Fatalf("GET /api/extension/model-key = %d %s", status, text)
	}
	return view.KeyState
}

type httpResult struct {
	text   string
	status int
}

func (f modelsFix) startPaste(t *testing.T, who *http.Cookie) <-chan httpResult {
	t.Helper()
	done := make(chan httpResult, 1)
	go func() {
		text, status := callAs(t, f.base, who, "POST", fmt.Sprintf("/api/vacancies/%d/application/paste", f.vacancy), map[string]any{"text": "We are looking for someone who loves payments."})
		done <- httpResult{text, status}
	}()
	return done
}

func (f modelsFix) checkableVacancy(t *testing.T, n int) string {
	t.Helper()
	v := insertFullVacancy(t, f.d, fmt.Sprintf("https://jobs.example.com/relay-%d", n), "Backend Engineer", fmt.Sprintf("Stackworks %d", n))
	seedFacts(t, f.d, v, "2026-01-01T00:00:00Z", "Fluent German")
	if _, err := f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'shortlist', '', '2026-01-01T00:00:00Z')`, v); err != nil {
		t.Fatal(err)
	}
	return shortlistcheck.Subject(1, v)
}

func (f modelsFix) heldUntilLater(t *testing.T, subject string) {
	t.Helper()
	waitFor(t, 5*time.Second, func() bool {
		var notBefore string
		f.d.QueryRow(`SELECT not_before FROM job WHERE kind=? AND subject=?`, shortlistcheck.Kind, subject).Scan(&notBefore)
		return notBefore > time.Now().Add(time.Second).UTC().Format(time.RFC3339)
	})
}

func TestRefusedOrWaitingKeyStopsOnlyBackgroundCalls(t *testing.T) {
	f := newModelsFix(t)
	me := browser{f, f.admin}
	f.save(t, f.admin, map[string]any{"provider": "anthropic", "allowPaidBulk": true})
	me.setState(t, "working")
	me.poll(t, 1)

	handedBackground := func(subject string) (map[string]any, bool) {
		t.Helper()
		if _, err := f.r.Enqueue(runner.Spec{Kind: shortlistcheck.Kind, Subject: subject}); err != nil {
			t.Fatal(err)
		}
		return me.poll(t, 3)
	}
	userCallGoes := func(when string) {
		t.Helper()
		done := f.startPaste(t, f.admin)
		task, ok := me.poll(t, 5)
		if !ok || task["kind"] != "preparation" {
			t.Fatalf("%s: a call the user started was not handed out, got %v", when, task)
		}
		if status := me.answer(t, task, map[string]any{"failure": "failed"}); status != 204 {
			t.Fatalf("%s: the answer = %d, want 204", when, status)
		}
		<-done
	}

	task, ok := handedBackground(f.checkableVacancy(t, 1))
	if !ok || task["kind"] != "shortlist_check" {
		t.Fatalf("with a working key a background call was not handed out, got %v", task)
	}
	me.answer(t, task, map[string]any{"text": `{"answers":[]}`})

	me.setState(t, "refused")
	held := f.checkableVacancy(t, 2)
	f.r.Enqueue(runner.Spec{Kind: shortlistcheck.Kind, Subject: held})
	f.heldUntilLater(t, held)
	if task, ok := me.poll(t, 1); ok {
		t.Fatalf("with a refused key a background call was handed out: %v", task)
	}
	userCallGoes("refused key")

	t0 := time.Now().Truncate(time.Second)
	f.clock.freeze(t0)
	done := f.startPaste(t, f.admin)
	task, _ = me.poll(t, 5)
	me.answer(t, task, map[string]any{"failure": "limit"})
	<-done
	if got := me.keyState(t); got != "waiting" {
		t.Fatalf("after a 429 the key state = %q, want waiting", got)
	}
	f.clock.freeze(t0.Add(10 * time.Minute))
	held = f.checkableVacancy(t, 3)
	f.r.Enqueue(runner.Spec{Kind: shortlistcheck.Kind, Subject: held})
	f.heldUntilLater(t, held)
	if task, ok := me.poll(t, 1); ok {
		t.Fatalf("exactly 10 minutes after a 429 a background call was handed out: %v", task)
	}
	userCallGoes("waiting key")

	f.clock.freeze(t0.Add(10*time.Minute + time.Second))
	if got := me.keyState(t); got != "working" {
		t.Fatalf("10 minutes 1 second after a 429 the key state = %q, want working", got)
	}
	task, ok = handedBackground(f.checkableVacancy(t, 4))
	if !ok || task["kind"] != "shortlist_check" {
		t.Fatalf("after the ten minutes a background call was not handed out, got %v", task)
	}
	me.answer(t, task, map[string]any{"text": `{"answers":[]}`})
}

func TestRelayHandsOwnCallsOnlyToThatAccountsBrowser(t *testing.T) {
	f := newModelsFix(t)
	_, grace := f.member(t, "grace")
	a, b := browser{f, f.admin}, browser{f, grace}
	for _, who := range []*http.Cookie{f.admin, grace} {
		f.save(t, who, map[string]any{"provider": "openai"})
		browser{f, who}.setState(t, "working")
	}

	done := f.startPaste(t, f.admin)
	if task, ok := b.poll(t, 1); ok {
		t.Fatalf("the browser of account B was handed a call of account A: %v", task)
	}
	task, ok := a.poll(t, 5)
	if !ok || task["kind"] != "preparation" || task["provider"] != "openai" {
		t.Fatalf("the browser of account A was handed %v, want its own call on its own provider", task)
	}
	if status := b.answer(t, task, map[string]any{"text": `{"questions":[]}`}); status != 404 {
		t.Errorf("account B's answer to account A's call = %d, want 404", status)
	}
	select {
	case r := <-done:
		t.Fatalf("account A's call ended with %d %s after account B's answer, want it still waiting", r.status, r.text)
	case <-time.After(200 * time.Millisecond):
	}
	if status := a.answer(t, task, map[string]any{"text": `{"questions":[{"label":"Tell us about a project","required":true,"options":[]}]}`}); status != 204 {
		t.Fatalf("account A's own answer = %d, want 204", status)
	}
	if r := <-done; r.status != 200 || !strings.Contains(r.text, "Tell us about a project") {
		t.Errorf("account A's call ended with %d %s, want the answer of its own browser", r.status, r.text)
	}

	for _, class := range []string{"user", "background"} {
		_, err := f.src.ForAccount(models.NamedTask("read_domain").Work, class, 0).Complete(context.Background(), models.Request{Prompt: "p"})
		if err == nil || !strings.Contains(err.Error(), noKeySentence) {
			t.Errorf("a %s call of the shared account ended with %v, want the refusal to add a key", class, err)
		}
	}
	for who, br := range map[string]browser{"A": a, "B": b} {
		if task, ok := br.poll(t, 1); ok {
			t.Errorf("the browser of account %s was handed a call of the shared account: %v", who, task)
		}
	}

	t.Run("a search task names only its provider and query and goes only to the browser of its own account", func(t *testing.T) {
		type outcome struct {
			hits []models.SearchHit
			err  error
		}
		done := make(chan outcome, 1)
		go func() {
			hits, err := f.gate.OwnSearch(t.Context(), "user", 1, 0, "tavily", "fernhill labs careers")
			done <- outcome{hits, err}
		}()
		if task, ok := b.poll(t, 1); ok {
			t.Fatalf("the browser of account B was handed a search of account A: %v", task)
		}
		task, ok := a.poll(t, 5)
		if !ok {
			t.Fatal("the browser of account A was handed no search task")
		}
		keys := make([]string, 0, len(task))
		for k := range task {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, []string{"id", "provider", "query", "type"}) || task["type"] != "search" || task["provider"] != "tavily" || task["query"] != "fernhill labs careers" {
			t.Fatalf("the search task = %v, want exactly id, type search, provider and query", task)
		}
		answer := map[string]any{"results": []map[string]string{{"title": "Fernhill Labs careers", "url": "https://careers.fernhilllabs.example/"}}}
		if status := b.answer(t, task, answer); status != 404 {
			t.Errorf("account B's answer to account A's search = %d, want 404", status)
		}
		select {
		case r := <-done:
			t.Fatalf("account A's search ended with %v, %v after account B's answer, want it still waiting", r.hits, r.err)
		case <-time.After(200 * time.Millisecond):
		}
		if status := a.answer(t, task, answer); status != 204 {
			t.Fatalf("account A's own answer = %d, want 204", status)
		}
		if r := <-done; r.err != nil || len(r.hits) != 1 || r.hits[0].URL != "https://careers.fernhilllabs.example/" {
			t.Errorf("account A's search ended with %v, %v, want the results of its own browser", r.hits, r.err)
		}
	})
}

func TestRelayUserCallNoBrowserTakesEndsAfterTwentySeconds(t *testing.T) {
	f := newModelsFix(t)
	f.save(t, f.admin, map[string]any{"provider": "anthropic", "allowPaidBulk": true})
	browser{f, f.admin}.setState(t, "working")
	f.clock.holdTimers(time.Now().Truncate(time.Second))

	page := fmt.Sprintf("/api/vacancies/%d/application", f.vacancy)
	question := []map[string]any{{"label": "Why does this team appeal to you?", "required": true, "options": []string{}}}
	if text, status := callAs(t, f.base, f.admin, "POST", page+"/questions", question); status != 200 {
		t.Fatalf("POST %s/questions = %d %s, want 200", page, status, text)
	}
	waitFor(t, 5*time.Second, func() bool { return f.clock.pending() == 1 })

	job := func() (state, failure string) {
		f.d.QueryRow(`SELECT state, error FROM job WHERE kind=? AND subject=?`, formread.AnswerKind, runner.JobSubject(1, f.vacancy)).Scan(&state, &failure)
		return state, failure
	}
	f.clock.advance(19 * time.Second)
	time.Sleep(200 * time.Millisecond)
	if state, failure := job(); state != "running" || failure != "" {
		t.Fatalf("19 seconds after the drafting call began waiting for a browser the job is %q with %q, want it still running", state, failure)
	}

	f.clock.advance(time.Second)
	var state, failure string
	waitFor(t, 5*time.Second, func() bool {
		state, failure = job()
		return state != "" && state != "queued" && state != "running"
	})
	const sentence = "Open Chrome with the Sifty extension on this computer."
	if state != "failed" || !strings.Contains(failure, sentence) {
		t.Errorf("after 20 seconds the drafting job ended %q %q, want failed with %q", state, failure, sentence)
	}
	if text, _ := callAs(t, f.base, f.admin, "GET", page, nil); !strings.Contains(text, sentence) {
		t.Errorf("the application page after 20 seconds = %s, want it to say %q", text, sentence)
	}
}
