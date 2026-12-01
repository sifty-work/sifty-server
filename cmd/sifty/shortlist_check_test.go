package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/analysis"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/facts"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

type checkFix struct {
	d       *db.DB
	r       *runner.Runner
	fm      *models.FakeModel
	base    string
	vacancy int64
	clock   *testClock
}

type checkOpts struct {
	idle bool
}

func seedFacts(t *testing.T, d *db.DB, vacancy int64, marker string, texts ...string) {
	t.Helper()
	for _, w := range analysis.Workers {
		var found []facts.Fact
		if w.Name() == "requirement_lines" {
			for _, text := range append(texts, "Go") {
				found = append(found, facts.Fact{Kind: facts.Requirement, Value: text, Flag: facts.Required, WorkerVersion: w.Version(), Source: facts.Source{Way: facts.Vocabulary}})
			}
		}
		found = append(found, facts.Fact{Kind: facts.Analysed, Value: marker, WorkerVersion: w.Version(), Source: facts.Source{Way: facts.Vocabulary}})
		if err := facts.Save(context.Background(), d, vacancy, 1, w.Name(), found); err != nil {
			t.Fatalf("seed facts: %v", err)
		}
	}
}

func newCheckFix(t *testing.T, o checkOpts) checkFix {
	t.Helper()
	d := openTestDB(t)
	clk := newTestClock()
	r := runner.New(d, nil, clk.Now, slog.Default())
	fm := &models.FakeModel{}
	registerKindsAt(t, r, d, fm, catalog.New(d, time.Now), clk.Now)
	base := newRouteServerWithReaders(t, d, r, candidate.Readers{PDF: candidate.ProgramText{Program: filepath.Join(t.TempDir(), "absent")}})
	if !o.idle {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		go r.Start(ctx)
	}
	vacancy := insertFullVacancy(t, d, "https://jobs.example.com/check-1", "Backend Engineer", "Stackworks")
	seedFacts(t, d, vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	f := checkFix{d: d, r: r, fm: fm, base: base, vacancy: vacancy, clock: clk}
	f.send(t, http.MethodPatch, "/api/me", map[string]any{
		"skills":       []map[string]any{{"name": "Go", "level": "Proficient"}},
		"languages":    []map[string]any{{"name": "German", "level": "C1"}},
		"email":        "someone@example.test",
		"legalName":    "Legal Q. Example",
		"displayName":  "Display Example",
		"phone":        "+000 000 0000",
		"linkedin":     "https://linkedin.example.test/in/someone",
		"github":       "https://github.example.test/someone",
		"x":            "https://x.example.test/someone",
		"website":      "https://someone.example.test",
		"demographics": map[string]any{"gender": "demographic-marker"},
	})
	f.send(t, http.MethodPatch, "/api/profiles/1", map[string]any{"name": "Profile Example", "targetRoles": []string{"Backend Engineer"}})
	return f
}

func (f checkFix) send(t *testing.T, method, path string, payload any) map[string]any {
	t.Helper()
	out, status := apiSend(t, method, f.base, path, payload)
	if status != http.StatusOK {
		t.Fatalf("%s %s: status %d: %v", method, path, status, out)
	}
	return out
}

func (f checkFix) move(t *testing.T, from, to string) {
	t.Helper()
	f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", f.vacancy), map[string]any{"profile": 1, "from": from, "to": to})
}

func (f checkFix) view(t *testing.T) map[string]any {
	t.Helper()
	out, status := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d?profile=1", f.vacancy))
	if status != http.StatusOK {
		t.Fatalf("GET vacancy: status %d: %v", status, out)
	}
	return out
}

func (f checkFix) check(t *testing.T) map[string]any {
	t.Helper()
	c, _ := f.view(t)["check"].(map[string]any)
	return c
}

func (f checkFix) idle(t *testing.T) {
	t.Helper()
	waitFor(t, 5*time.Second, func() bool {
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='shortlist_check' AND state IN ('queued','running')`).Scan(&n)
		return n == 0
	})
}

func (f checkFix) jobs(t *testing.T) int {
	t.Helper()
	var n int
	f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='shortlist_check'`).Scan(&n)
	return n
}

func (f checkFix) answers(t *testing.T) []any {
	t.Helper()
	a, _ := f.check(t)["answers"].([]any)
	return a
}

func germanReply() models.Response {
	return checkReply(map[string]string{"requirement": "Fluent German", "verdict": "met", "reason": "The candidate lists German at C1.", "excerpt": "German (C1)"})
}

func checkReply(answers ...map[string]string) models.Response {
	b, _ := json.Marshal(map[string]any{"answers": answers})
	return models.Response{Text: string(b)}
}

func TestShortlistingQueuesOneCheckWhoseAnswerStandsBesideTheOpenRequirement(t *testing.T) {
	f := newCheckFix(t, checkOpts{})
	f.fm.AddReply(germanReply())
	waitFor(t, 5*time.Second, func() bool {
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='recompute_fit' AND state IN ('queued','running')`).Scan(&n)
		return n == 0
	})
	meBefore, _ := apiGet(t, f.base, "/api/me")
	bandBefore := f.view(t)["band"]
	fitBefore := f.view(t)["fit"]

	f.move(t, "inbox", "shortlist")
	waitFor(t, 5*time.Second, func() bool { return len(f.answers(t)) == 1 })
	f.idle(t)

	if n := len(f.fm.Calls()); n != 1 {
		t.Fatalf("model calls = %d, want 1", n)
	}
	a := f.answers(t)[0].(map[string]any)
	if a["requirement"] != "Fluent German" || a["verdict"] != "✓" || a["excerpt"] != "German (C1)" || a["reason"] == "" {
		t.Errorf("answer = %v", a)
	}
	view := f.view(t)
	if !reflect.DeepEqual(view["band"], bandBefore) || !reflect.DeepEqual(view["fit"], fitBefore) {
		t.Errorf("Fit or the requirements counter changed:\nband %v -> %v\nfit %v -> %v", bandBefore, view["band"], fitBefore, view["fit"])
	}
	if meAfter, _ := apiGet(t, f.base, "/api/me"); !reflect.DeepEqual(meBefore, meAfter) {
		t.Errorf("My data changed: %v -> %v", meBefore, meAfter)
	}
	if c := f.check(t); c["outdated"] != false || c["retry"] != false || c["state"] != nil {
		t.Errorf("a finished check carries state or outdated mark: %v", c)
	}
}

func TestShortlistCheckAnswerStandsBesideTheSkillItDecides(t *testing.T) {
	f := newCheckFix(t, checkOpts{})
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Kafka is a plus")
	f.fm.AddReply(checkReply(map[string]string{"requirement": "Kafka is a plus", "verdict": "met", "reason": "The candidate lists Kafka at C1.", "excerpt": "German (C1)"}))
	bandBefore := f.view(t)["band"]

	f.move(t, "inbox", "shortlist")
	waitFor(t, 5*time.Second, func() bool { return len(f.answers(t)) == 1 })
	f.idle(t)

	calls := f.fm.Calls()
	if len(calls) != 1 {
		t.Fatalf("model calls = %d, want 1", len(calls))
	}
	asked := calls[0].Prompt[strings.Index(calls[0].Prompt, "\nREQUIREMENTS TO DECIDE\n"):strings.Index(calls[0].Prompt, "\nVACANCY FACTS")]
	if !strings.Contains(asked, "- Kafka is a plus\n") || strings.Contains(asked, "- Go\n") {
		t.Errorf("the check must be asked about the skill left at ? and not about the decided one: %q", asked)
	}
	a := f.answers(t)[0].(map[string]any)
	if a["requirement"] != "Kafka is a plus" || a["verdict"] != "✓" || !reflect.DeepEqual(a["skills"], []any{"Kafka"}) {
		t.Errorf("answer = %v, want it stated beside the skill Kafka", a)
	}
	if band := f.view(t)["band"]; !reflect.DeepEqual(band, bandBefore) {
		t.Errorf("Fit or the requirements counter changed:\n%v\n%v", bandBefore, band)
	}
}

func TestTextHandedToTheModelHoldsSkillsAndEvidenceButNoContactsLegalNameOrFormAnswers(t *testing.T) {
	f := newCheckFix(t, checkOpts{})
	f.fm.AddReply(germanReply())
	f.fm.AddReply(germanReply())
	f.send(t, http.MethodPatch, "/api/profiles/1", map[string]any{"relocation": "places", "relocationPlaces": []string{"CA", "north_america"}})
	f.send(t, http.MethodPost, "/api/qa", map[string]any{"question": "Why do you want this job?", "answer": "Because of the unique-form-answer-marker."})
	doc := f.send(t, http.MethodPost, "/api/documents", map[string]any{"name": "cv.txt", "text": "Payment systems engineer with unique-evidence-marker."})
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/documents/%.0f", doc["id"]), map[string]any{"evidence": true})

	f.move(t, "inbox", "shortlist")
	f.idle(t)

	calls := f.fm.Calls()
	if len(calls) != 1 {
		t.Fatalf("model calls = %d, want 1", len(calls))
	}
	prompt := calls[0].Prompt
	for _, want := range []string{"Go (Proficient)", "German (C1)", "unique-evidence-marker", "Fluent German", "willing to relocate to: Canada, North America"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, banned := range []string{
		"someone@example.test", "Legal Q. Example", "unique-form-answer-marker", "Display Example",
		"+000 000 0000", "linkedin.example.test", "github.example.test", "x.example.test",
		"someone.example.test", "demographic-marker", "Profile Example", "relocation: places",
	} {
		if strings.Contains(prompt, banned) {
			t.Errorf("prompt holds %q", banned)
		}
	}

	f.send(t, http.MethodPatch, "/api/profiles/1", map[string]any{"relocation": "no"})
	f.check(t)
	f.idle(t)
	calls = f.fm.Calls()
	if len(calls) != 2 {
		t.Fatalf("model calls after the profile changed = %d, want 2", len(calls))
	}
	if !strings.Contains(calls[1].Prompt, "not willing to relocate") || strings.Contains(calls[1].Prompt, "willing to relocate to") || strings.Contains(calls[1].Prompt, "anywhere") {
		t.Error("a profile that does not relocate is handed to the model as willing")
	}
}

func TestMovingOutOfShortlistAndBackWithNothingChangedMakesNoSecondCall(t *testing.T) {
	f := newCheckFix(t, checkOpts{})
	f.fm.AddReply(germanReply())
	f.move(t, "inbox", "shortlist")
	f.idle(t)
	f.move(t, "shortlist", "inbox")
	f.move(t, "inbox", "shortlist")
	f.view(t)
	f.idle(t)

	if n := len(f.fm.Calls()); n != 1 {
		t.Errorf("model calls = %d, want 1", n)
	}
	if n := f.jobs(t); n != 1 {
		t.Errorf("checks queued = %d, want 1", n)
	}
	f.move(t, "shortlist", "inbox")
	if c := f.view(t)["check"]; c != nil {
		t.Errorf("a vacancy in Inbox shows a check: %v", c)
	}
}

func TestSavingMyDataMakesNoCallMarksTheCheckOutdatedAndOpeningRunsItOnce(t *testing.T) {
	f := newCheckFix(t, checkOpts{})
	f.fm.AddReply(germanReply())
	f.fm.AddReply(checkReply(map[string]string{"requirement": "Fluent German", "verdict": "met", "reason": "The candidate lists German at C2.", "excerpt": "German (C2)"}))
	f.move(t, "inbox", "shortlist")
	f.idle(t)

	f.send(t, http.MethodPatch, "/api/me", map[string]any{"languages": []map[string]any{{"name": "German", "level": "C2"}}})
	time.Sleep(50 * time.Millisecond)
	if n := len(f.fm.Calls()); n != 1 {
		t.Fatalf("saving My data made a model call: calls = %d", n)
	}
	if n := f.jobs(t); n != 1 {
		t.Fatalf("saving My data queued a check: jobs = %d", n)
	}

	opened := f.check(t)
	if opened["outdated"] != true || !strings.HasPrefix(fmt.Sprint(opened["note"]), "Based on your data of ") || opened["made"] == "" {
		t.Errorf("outdated check = %v", opened)
	}
	if len(opened["answers"].([]any)) != 1 {
		t.Errorf("the old answer is not shown while the check is outdated: %v", opened)
	}
	f.idle(t)
	if n := len(f.fm.Calls()); n != 2 {
		t.Errorf("opening the page ran the check %d times in total, want 2", n)
	}
	if c := f.check(t); c["outdated"] != false {
		t.Errorf("check still outdated after it ran again: %v", c)
	}
	if n := len(f.fm.Calls()); n != 2 {
		t.Errorf("opening a current check made a call: %d", n)
	}
}

func TestOpeningTwiceWhileTheCheckIsWaitingQueuesNothingMore(t *testing.T) {
	f := newCheckFix(t, checkOpts{idle: true})
	f.move(t, "inbox", "shortlist")
	f.view(t)
	f.view(t)
	if n := f.jobs(t); n != 1 {
		t.Errorf("jobs = %d, want 1", n)
	}
}

func TestAnalysingTheTextAgainWithChangedFactsMarksTheCheckOutdated(t *testing.T) {
	f := newCheckFix(t, checkOpts{idle: true})
	f.fm.AddReply(germanReply())
	f.move(t, "inbox", "shortlist")
	runCheckJobs(t, f)
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	if c := f.check(t); c["outdated"] != false {
		t.Fatalf("check outdated although the facts did not change: %v", c)
	}
	seedFacts(t, f.d, f.vacancy, "2026-03-03T00:00:00Z", "Fluent German")
	if c := f.check(t); c["outdated"] != true {
		t.Errorf("check not outdated after the facts changed: %v", c)
	}
}

func runCheckJobs(t *testing.T, f checkFix) {
	t.Helper()
	var ids []int64
	rows, _ := f.d.Query(`SELECT id FROM job WHERE kind='shortlist_check' AND state='queued' ORDER BY id`)
	for rows.Next() {
		var id int64
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		var subject string
		f.d.QueryRow(`SELECT subject FROM job WHERE id=?`, id).Scan(&subject)
		if err := runShortlistCheck(context.Background(), &runner.Job{Subject: subject}, f.d, func(int64) models.Model { return f.fm }, time.Now); err != nil {
			t.Fatalf("run check: %v", err)
		}
		f.d.Exec(`UPDATE job SET state='done' WHERE id=?`, id)
	}
}

func TestStoredAnswerWhoseRequirementTextMatchesNoCurrentLineIsNotShown(t *testing.T) {
	f := newCheckFix(t, checkOpts{idle: true})
	f.fm.AddReply(germanReply())
	f.move(t, "inbox", "shortlist")
	runCheckJobs(t, f)
	if len(f.answers(t)) != 1 {
		t.Fatalf("answer not shown before the requirements changed")
	}
	seedFacts(t, f.d, f.vacancy, "2026-02-02T00:00:00Z", "German fluency")
	if a := f.answers(t); len(a) != 0 {
		t.Errorf("answer for a requirement text that no longer exists is shown: %v", a)
	}
}

func TestOpeningThePageAfterAFailedCheckQueuesNothingAndRetryMakesExactlyOneMoreCall(t *testing.T) {
	f := newCheckFix(t, checkOpts{idle: true})
	f.move(t, "inbox", "shortlist")
	for range 3 {
		f.fm.AddError(errors.New("model unreachable"))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.r.Start(ctx)
	go func() {
		for ctx.Err() == nil {
			time.Sleep(5 * time.Millisecond)
			f.clock.Advance(5 * time.Minute)
			f.r.Wake()
		}
	}()
	waitFor(t, 5*time.Second, func() bool {
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='shortlist_check' AND state='failed'`).Scan(&n)
		return n == 1
	})

	calls := len(f.fm.Calls())
	f.check(t)
	f.check(t)
	if n := f.jobs(t); n != 1 {
		t.Errorf("opening the page after a failure queued another check: jobs = %d", n)
	}
	if n := len(f.fm.Calls()); n != calls {
		t.Errorf("opening the page after a failure called the model %d more times", n-calls)
	}

	f.fm.AddReply(germanReply())
	f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/shortlist-check/retry", f.vacancy), map[string]any{"profile": 1})
	waitFor(t, 5*time.Second, func() bool { return len(f.answers(t)) == 1 })
	if n := len(f.fm.Calls()); n != calls+1 {
		t.Errorf("the retry made %d calls, want 1", n-calls)
	}
}

func TestPromptTooLongForTheProviderEndsTheCheckAtOnce(t *testing.T) {
	f := newCheckFix(t, checkOpts{idle: true})
	f.move(t, "inbox", "shortlist")
	f.fm.AddError(fmt.Errorf("%w: length 90000, limit 8000", models.ErrPromptTooLong))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.r.Start(ctx)
	waitFor(t, 5*time.Second, func() bool {
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='shortlist_check' AND state='failed'`).Scan(&n)
		return n == 1
	})
	if n := len(f.fm.Calls()); n != 1 {
		t.Errorf("model calls = %d, want 1", n)
	}
	var attempts int
	f.d.QueryRow(`SELECT attempts FROM job WHERE kind='shortlist_check'`).Scan(&attempts)
	if attempts != 1 {
		t.Errorf("attempts = %d, want 1", attempts)
	}
}

func TestPaidProviderWithoutPaidBulkAllowanceEndsTheCheckWithItsReason(t *testing.T) {
	var reqCount atomic.Int64
	fakeProv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(fakeProv.Close)

	dir := t.TempDir()
	cfg := fmt.Sprintf(`providers:
  paidbox: {type: openai, model: gpt-turbo, cost: paid, endpoint: %q}
work: {reading: paidbox, shortlist_check: paidbox, preparation: paidbox}
`, fakeProv.URL)
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatalf("write sifty.yaml: %v", err)
	}
	seed, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open seed db: %v", err)
	}
	vid := insertFullVacancy(t, seed, "https://jobs.example.com/paid-check", "Backend Engineer", "Stackworks")
	seedFacts(t, seed, vid, "2026-01-01T00:00:00Z", "Fluent German")
	seed.Close()

	port, cancel := startServer(t, dir, false)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if _, status := apiSend(t, http.MethodPost, base, fmt.Sprintf("/api/vacancies/%d/decision", vid), map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"}); status != http.StatusOK {
		t.Fatalf("decision: status %d", status)
	}

	var check map[string]any
	waitFor(t, 5*time.Second, func() bool {
		view, _ := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d?profile=1", vid))
		check, _ = view["check"].(map[string]any)
		return check != nil && check["retry"] == true
	})
	if state := fmt.Sprint(check["state"]); !strings.Contains(state, "The provider is paid, so this work is refused") {
		t.Errorf("state = %q", state)
	}
	if n := reqCount.Load(); n != 0 {
		t.Errorf("paid provider received %d requests, want 0", n)
	}
}

func TestCheckOfTheVacancyOpenedLastRunsNext(t *testing.T) {
	f := newCheckFix(t, checkOpts{idle: true})
	ids := map[string]int64{"alpha": f.vacancy}
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Requirement of alpha")
	for _, name := range []string{"beta", "gamma"} {
		ids[name] = insertFullVacancy(t, f.d, "https://jobs.example.com/"+name, "Role "+name, "Company "+name)
		seedFacts(t, f.d, ids[name], "2026-01-01T00:00:00Z", "Requirement of "+name)
	}
	for _, name := range []string{"alpha", "beta", "gamma"} {
		f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", ids[name]), map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
	}
	ts := f.clock.Now().UTC().Format(time.RFC3339)
	if _, err := f.d.Exec(`UPDATE job SET not_before=? WHERE kind='shortlist_check'`, f.clock.Now().Add(time.Hour).UTC().Format(time.RFC3339)); err != nil {
		t.Fatalf("delay checks: %v", err)
	}
	if _, err := f.d.Exec(`INSERT INTO job (kind, subject, priority, state, attempts, not_before, progress, error, created, updated)
		VALUES ('shortlist_check', '1/999', 0, 'running', 1, ?, '{}', '', ?, ?)`, ts, ts, ts); err != nil {
		t.Fatalf("insert running check: %v", err)
	}
	var state string
	for _, name := range []string{"gamma", "beta"} {
		out, status := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d?profile=1", ids[name]))
		if status != http.StatusOK {
			t.Fatalf("GET vacancy %s: status %d", name, status)
		}
		c, _ := out["check"].(map[string]any)
		state, _ = c["state"].(string)
	}
	if state != "Waiting for the model: 1 ahead" {
		t.Errorf("state of the check opened last = %q, want one ahead", state)
	}

	f.d.Exec(`UPDATE job SET state='done' WHERE subject='1/999'`)
	for _, name := range []string{"beta", "gamma", "alpha"} {
		f.fm.AddReply(checkReply(map[string]string{"requirement": "Requirement of " + name, "verdict": "met", "reason": "The candidate lists German at C1.", "excerpt": "German (C1)"}))
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.r.Start(ctx)
	waitFor(t, 5*time.Second, func() bool {
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='shortlist_check' AND state='done' AND subject=?`, fmt.Sprintf("1/%d", ids["beta"])).Scan(&n)
		return n == 1
	})
	if n := len(f.fm.Calls()); n != 1 {
		t.Fatalf("model calls before the delay passed = %d, want 1", n)
	}
	f.clock.Advance(2 * time.Hour)
	f.r.Wake()
	waitFor(t, 5*time.Second, func() bool { return len(f.fm.Calls()) >= 3 })
	f.idle(t)

	var order []string
	for _, c := range f.fm.Calls() {
		for _, name := range []string{"alpha", "beta", "gamma"} {
			if strings.Contains(c.Prompt, "Requirement of "+name) {
				order = append(order, name)
			}
		}
	}
	if want := []string{"beta", "gamma", "alpha"}; !reflect.DeepEqual(order, want) {
		t.Errorf("the model was asked about %v, want %v", order, want)
	}
	if n := len(f.fm.Calls()); n != 3 {
		t.Errorf("model calls = %d, want 3", n)
	}
}

type readySource struct {
	fixedModel
	ready *atomic.Bool
}

func (s readySource) Ready(string) error {
	if s.ready.Load() {
		return nil
	}
	return errors.New("no model chosen")
}

func TestFitRecomputeQueuesMissingAndOutdatedShortlistChecks(t *testing.T) {
	d := openTestDB(t)
	var clockMu sync.Mutex
	clock := time.Now()
	now := func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return clock }
	advance := func(d time.Duration) { clockMu.Lock(); clock = clock.Add(d); clockMu.Unlock() }
	r := runner.New(d, nil, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	fm := &models.FakeModel{}
	ready := &atomic.Bool{}
	src := readySource{fixedModel{fm}, ready}
	registerKindsOn(t, r, d, func(*db.DB, *config.Store) modelSource { return src },
		filepath.Join(t.TempDir(), "sifty.yaml"), catalog.New(d, time.Now), time.Now, fetchtest.NewMap())
	r.Register(runner.Kind{Name: shortlistcheck.Kind, Serial: true, Run: func(ctx context.Context, _ *runner.Job) error {
		<-ctx.Done()
		return ctx.Err()
	}})
	base := newRouteServerOn(t, d, r, candidate.Readers{}, nil, nil)
	insertProfile(t, d, 1, "Backend Engineer")
	var vid [6]int64
	for i := range vid {
		vid[i] = insertFullVacancy(t, d, fmt.Sprintf("https://jobs.example.com/early-%d", i), "Backend Engineer", "Stackworks")
		seedFacts(t, d, vid[i], "2026-01-01T00:00:00Z", "Fluent German")
	}
	current, outdated, never, failed, dismissed, unlisted := vid[0], vid[1], vid[2], vid[3], vid[4], vid[5]
	d.Exec(`UPDATE vacancy_source SET missed=2 WHERE vacancy_id=?`, unlisted)
	for _, v := range []int64{current, outdated, never, failed, unlisted} {
		d.Exec(`INSERT INTO decision (profile,vacancy,stage,reason,decided_at) VALUES (1,?,'shortlist','','2026-01-01T00:00:00Z')`, v)
	}
	d.Exec(`INSERT INTO decision (profile,vacancy,stage,reason,decided_at) VALUES (1,?,'dismissed','','2026-01-01T00:00:00Z')`, dismissed)
	digest, err := shortlistcheck.Digest(t.Context(), d, 1, current)
	if err != nil {
		t.Fatal(err)
	}
	for v, dg := range map[int64]string{current: digest, outdated: "stale", failed: "stale"} {
		if err := shortlistcheck.Save(t.Context(), d, 1, v, dg, shortlistcheck.Check{}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	stamp := time.Now().UTC().Format(time.RFC3339)
	d.Exec(`INSERT INTO job (kind,subject,priority,state,error,not_before,created,updated) VALUES ('shortlist_check',?,0,'failed','model down',?,?,?)`, shortlistcheck.Subject(1, failed), stamp, stamp, stamp)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Start(ctx)

	tick := func(after time.Duration) {
		t.Helper()
		if err := queueShortlistChecks(t.Context(), now().Add(after), r, d, src); err != nil {
			t.Fatal(err)
		}
	}
	recomputed := func() {
		t.Helper()
		waitFor(t, 5*time.Second, func() bool {
			var n int
			d.QueryRow(`SELECT count(*) FROM job WHERE kind='recompute_fit' AND state IN ('queued','running')`).Scan(&n)
			return n == 0
		})
	}
	recompute := func() {
		t.Helper()
		r.Enqueue(runner.Spec{Kind: "recompute_fit"})
		recomputed()
		tick(3 * time.Minute)
	}
	queued := func() map[string]int {
		t.Helper()
		got := map[string]int{}
		rows, err := d.Query(`SELECT subject, priority FROM job WHERE kind='shortlist_check' AND state!='failed'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var subject string
			var priority int
			rows.Scan(&subject, &priority)
			if priority != 0 {
				t.Errorf("check %s queued at priority %d, want the usual 0", subject, priority)
			}
			got[subject]++
		}
		return got
	}
	sub := func(vs ...int64) map[string]int {
		m := map[string]int{}
		for _, v := range vs {
			m[shortlistcheck.Subject(1, v)] = 1
		}
		return m
	}

	recompute()
	if got := queued(); len(got) != 0 {
		t.Fatalf("checks queued with no model chosen: %v", got)
	}
	ready.Store(true)
	recompute()
	if got := queued(); !reflect.DeepEqual(got, sub(outdated, never)) {
		t.Fatalf("queued checks = %v, want the outdated and the never checked one only", got)
	}
	recompute()
	if got := queued(); !reflect.DeepEqual(got, sub(outdated, never)) {
		t.Errorf("a second recompute changed the queue: %v", got)
	}

	for _, level := range []string{"C1", "C2"} {
		if _, status := apiSend(t, http.MethodPatch, base, "/api/me", map[string]any{"languages": []map[string]any{{"name": "German", "level": level}}}); status != http.StatusOK {
			t.Fatalf("PATCH /api/me: status %d", status)
		}
		recomputed()
		tick(90 * time.Second)
		advance(90 * time.Second)
	}
	if got := queued(); got[shortlistcheck.Subject(1, current)] != 0 {
		t.Fatalf("a check queued before the inputs were quiet: %v", got)
	}
	tick(3 * time.Minute)
	if got := queued(); !reflect.DeepEqual(got, sub(current, outdated, never)) {
		t.Fatalf("after two edits of My data the queue = %v, want one check each for the three due vacancies", got)
	}
	if got := queued(); got[shortlistcheck.Subject(1, dismissed)] != 0 || got[shortlistcheck.Subject(1, failed)] != 0 {
		t.Errorf("a check queued for the dismissed vacancy or the failed one: %v", got)
	}
}
