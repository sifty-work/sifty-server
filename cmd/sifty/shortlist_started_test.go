package main

import (
	"fmt"
	"io"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

const checkAnswered = `{"answers":[]}`

func (c *frozenClock) hold(at time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frozen, c.manual = &at, true
}

func (c *frozenClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	at := c.frozen.Add(d)
	c.frozen = &at
	var later []manualTimer
	for _, timer := range c.timers {
		if timer.at.After(at) {
			later = append(later, timer)
			continue
		}
		timer.ch <- at
	}
	c.timers = later
}

func newStartedFix(t *testing.T, choice map[string]any) (modelsFix, browser) {
	t.Helper()
	f := newModelsFix(t)
	f.save(t, f.admin, map[string]any{"provider": "anthropic"})
	f.save(t, f.admin, choice)
	me := browser{f, f.admin}
	me.setState(t, "working")
	return f, me
}

func (f modelsFix) inInbox(t *testing.T, requirement string) int64 {
	t.Helper()
	v := insertFullVacancy(t, f.d, "https://jobs.example.com/"+strings.ReplaceAll(requirement, " ", "-"), "Backend Engineer", "Works of "+requirement)
	seedFacts(t, f.d, v, "2026-01-01T00:00:00Z", requirement)
	return v
}

func (f modelsFix) request(t *testing.T, method, path string, body any) string {
	t.Helper()
	text, status := callAs(t, f.base, f.admin, method, path, body)
	if status != 200 {
		t.Fatalf("%s %s = %d %s, want 200", method, path, status, text)
	}
	return text
}

func (f modelsFix) decide(t *testing.T, vacancy int64, from, to string) {
	t.Helper()
	f.request(t, "POST", fmt.Sprintf("/api/vacancies/%d/decision", vacancy), map[string]any{"profile": 1, "from": from, "to": to})
}

func (f modelsFix) open(t *testing.T, vacancy int64) string {
	t.Helper()
	return f.request(t, "GET", fmt.Sprintf("/api/vacancies/%d?profile=1", vacancy), nil)
}

func (f modelsFix) checksSettled(t *testing.T) {
	t.Helper()
	waitFor(t, 5*time.Second, func() bool { return len(f.r.Active(shortlistcheck.Kind)) == 0 })
}

func (f modelsFix) failedCheck(t *testing.T, subject, failure string) {
	t.Helper()
	stamp := time.Now().UTC().Format(time.RFC3339)
	if _, err := f.d.Exec(`INSERT INTO job (kind,subject,priority,state,error,not_before,created,updated) VALUES (?,?,0,'failed',?,?,?,?)`, shortlistcheck.Kind, subject, failure, stamp, stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

func (b browser) answerChecks(t *testing.T, requirements ...string) []string {
	t.Helper()
	var checked []string
	for task, ok := b.poll(t, 2); ok; task, ok = b.poll(t, 2) {
		for _, requirement := range requirements {
			if strings.Contains(fmt.Sprint(task["prompt"]), requirement) {
				checked = append(checked, requirement)
			}
		}
		b.answer(t, task, map[string]any{"text": checkAnswered})
	}
	return checked
}

func (b browser) failEveryAttempt(t *testing.T, subject, failure string) {
	t.Helper()
	const latest = `FROM job WHERE kind=? AND subject=? ORDER BY id DESC LIMIT 1`
	for attempt, state := 1, ""; attempt <= 3 && state != "failed"; attempt++ {
		task, ok := b.poll(t, 5)
		if !ok {
			t.Fatalf("attempt %d of check %s was not handed to the browser", attempt, subject)
		}
		b.answer(t, task, map[string]any{"failure": failure})
		waitFor(t, 5*time.Second, func() bool {
			var notBefore string
			b.f.d.QueryRow(`SELECT state, not_before `+latest, shortlistcheck.Kind, subject).Scan(&state, &notBefore)
			return state == "failed" || (state == "queued" && notBefore > time.Now().Add(time.Second).UTC().Format(time.RFC3339))
		})
		if _, err := b.f.d.Exec(`UPDATE job SET not_before='2026-01-01T00:00:00Z' WHERE state='queued' AND id=(SELECT id `+latest+`)`, shortlistcheck.Kind, subject); err != nil {
			t.Fatal(err)
		}
		if attempt < 3 {
			b.f.r.Wake()
		}
	}
}

func checkedVacancy(t *testing.T, subject string) int64 {
	t.Helper()
	_, vacancy, err := shortlistcheck.ParseSubject(subject)
	if err != nil {
		t.Fatal(err)
	}
	return vacancy
}

func TestWithoutPaidBulkWorkOnlyTheOpenedShortlistVacancyIsChecked(t *testing.T) {
	f, me := newStartedFix(t, map[string]any{"allowPaidBulk": false})
	me.poll(t, 1)
	unopened, opened := f.inInbox(t, "Fluent German"), f.inInbox(t, "Fluent Dutch")
	f.decide(t, unopened, "inbox", "shortlist")
	f.decide(t, opened, "inbox", "shortlist")
	checked := me.answerChecks(t, "Fluent German", "Fluent Dutch")
	f.checksSettled(t)
	f.r.Enqueue(runner.Spec{Kind: "recompute_fit"})
	waitFor(t, 5*time.Second, func() bool {
		last, ok := f.r.Last("recompute_fit")
		return ok && last.State == "done"
	})
	backgroundTick(f.r, f.d, f.src, false, slog.New(slog.NewTextHandler(io.Discard, nil)))(time.Now().Add(3 * time.Minute))
	f.open(t, opened)

	checked = append(checked, me.answerChecks(t, "Fluent German", "Fluent Dutch")...)
	if !reflect.DeepEqual(checked, []string{"Fluent Dutch"}) {
		t.Errorf("paid calls were made for the vacancies asking %q, want one call, for the opened vacancy asking Fluent Dutch", checked)
	}
}

func TestAnswerTwoMinutesAfterTheOpenedCheckWasHandedOutIsAccepted(t *testing.T) {
	f, me := newStartedFix(t, map[string]any{"allowPaidBulk": false})
	subject := f.checkableVacancy(t, 1)
	f.clock.hold(time.Now().Truncate(time.Second))
	handed := make(chan map[string]any, 1)
	go func() {
		task, _ := me.poll(t, 1)
		handed <- task
	}()
	f.open(t, checkedVacancy(t, subject))
	var task map[string]any
	select {
	case task = <-handed:
	case <-time.After(3 * time.Second):
		f.clock.advance(2 * time.Second)
		task = <-handed
	}
	f.clock.advance(2 * time.Minute)
	time.Sleep(300 * time.Millisecond)
	if status := me.answer(t, task, map[string]any{"text": checkAnswered}); status != 204 {
		t.Errorf("the answer 2 minutes after the check %v was handed out = %d, want 204", task["id"], status)
	}
}

func TestOpeningOrShortlistingAgainDoesNotHurryTheNextPaidAttempt(t *testing.T) {
	f, me := newStartedFix(t, map[string]any{"allowPaidBulk": false})
	me.poll(t, 1)
	first, second := f.checkableVacancy(t, 1), f.checkableVacancy(t, 2)
	for _, subject := range []string{first, second} {
		f.open(t, checkedVacancy(t, subject))
		task, ok := me.poll(t, 5)
		if !ok {
			t.Fatalf("after the vacancy of check %s was opened the browser was handed no check", subject)
		}
		me.answer(t, task, map[string]any{"failure": "failed"})
		f.heldUntilLater(t, subject)
	}

	vacancy := checkedVacancy(t, first)
	f.open(t, vacancy)
	f.decide(t, vacancy, "shortlist", "inbox")
	f.decide(t, vacancy, "inbox", "shortlist")
	if task, ok := me.poll(t, 3); ok {
		t.Errorf("before the next attempt was due the browser was handed another paid call: %v", task)
	}
}

func TestShortlistingAgainAfterTheOpenedCheckFailedMakesNoPaidCall(t *testing.T) {
	f, me := newStartedFix(t, map[string]any{"allowPaidBulk": false})
	me.poll(t, 1)
	subject := f.checkableVacancy(t, 1)
	vacancy := checkedVacancy(t, subject)
	f.open(t, vacancy)
	me.failEveryAttempt(t, subject, "failed")

	f.decide(t, vacancy, "shortlist", "inbox")
	f.decide(t, vacancy, "inbox", "shortlist")
	if task, ok := me.poll(t, 3); ok {
		t.Errorf("after the failed vacancy was shortlisted again and not opened the browser was handed a paid call: %v", task)
	}
}
