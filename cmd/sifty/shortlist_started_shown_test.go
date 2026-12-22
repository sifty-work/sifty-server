package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

func TestRetryRunsTheCheckWithoutPaidBulkWork(t *testing.T) {
	f, me := newStartedFix(t, map[string]any{"allowPaidBulk": false})
	me.poll(t, 1)
	subject := f.checkableVacancy(t, 1)
	f.failedCheck(t, subject, "Your browser did not answer.")
	f.request(t, "POST", fmt.Sprintf("/api/vacancies/%d/shortlist-check/retry", checkedVacancy(t, subject)), map[string]any{"profile": 1})
	if task, _ := me.poll(t, 5); task["kind"] != "shortlist_check" {
		t.Errorf("after Retry the browser was handed %v, want the Shortlist check", task)
	}
}

func TestOpeningRunsACheckRefusedEarlierForPaidBulkWork(t *testing.T) {
	f, me := newStartedFix(t, map[string]any{"allowPaidBulk": false})
	me.poll(t, 1)
	subject := f.checkableVacancy(t, 1)
	f.failedCheck(t, subject, models.ErrBulkOnPaid.Sentence())
	f.open(t, checkedVacancy(t, subject))
	if task, _ := me.poll(t, 5); task["kind"] != "shortlist_check" {
		t.Errorf("after the vacancy was opened the browser was handed %v, want the Shortlist check", task)
	}
}

func TestOpeningRunsACheckTheDailyLimitHolds(t *testing.T) {
	f, me := newStartedFix(t, map[string]any{"allowPaidBulk": true, "dailyLimit": 1})
	me.poll(t, 1)
	f.r.Enqueue(runner.Spec{Kind: shortlistcheck.Kind, Subject: f.checkableVacancy(t, 1)})
	task, ok := me.poll(t, 5)
	if !ok {
		t.Fatal("below the daily limit the browser was handed no background check")
	}
	me.answer(t, task, map[string]any{"text": checkAnswered})
	f.checksSettled(t)
	held := f.checkableVacancy(t, 2)
	f.r.Enqueue(runner.Spec{Kind: shortlistcheck.Kind, Subject: held})
	f.heldUntilLater(t, held)

	f.open(t, checkedVacancy(t, held))
	if task, _ := me.poll(t, 5); task["kind"] != "shortlist_check" {
		t.Errorf("after the vacancy was opened the browser was handed %v, want the Shortlist check", task)
	}
}

func TestOpenedCheckNoBrowserTakesAsksToOpenChrome(t *testing.T) {
	f, _ := newStartedFix(t, map[string]any{"allowPaidBulk": false})
	subject := f.checkableVacancy(t, 1)
	f.clock.hold(time.Now().Truncate(time.Second))
	page := f.open(t, checkedVacancy(t, subject))
	const want = "Check failed: Open Chrome with the Sifty extension on this computer"
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline) && !strings.Contains(page, want); page = f.open(t, checkedVacancy(t, subject)) {
		time.Sleep(100 * time.Millisecond)
		f.clock.advance(21 * time.Second)
	}
	if !strings.Contains(page, want) {
		t.Errorf("the vacancy page after more than 20 seconds with no browser = %s, want it to say %q", page, want)
	}
}
