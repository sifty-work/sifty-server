package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type topicsFix struct {
	d     *db.DB
	base  string
	model *models.FakeModel
}

const topicsReply = `{"facts":[
{"n":1,"statement":"Fluent German","topic":"Work conditions"},
{"n":2,"statement":"Led a team of twenty engineers in Berlin","topic":"Experience and roles"},
{"n":3,"statement":"Writes Rust services","topic":"Skills and tools"}],
"questions":[{"n":1,"group":"Cover letter"}]}`

func newTopicsFix(t *testing.T) topicsFix {
	t.Helper()
	m := &models.FakeModel{}
	m.AddReply(models.Response{Text: topicsReply})
	f := newTopicsFixOn(t, m)
	f.model = m
	return f
}

type heldModel struct{ started, release chan struct{} }

func (h heldModel) Complete(context.Context, models.Request) (models.Response, error) {
	close(h.started)
	select {
	case <-h.release:
		return models.Response{Text: topicsReply}, nil
	case <-time.After(5 * time.Second):
		return models.Response{}, errors.New("the model was never released")
	}
}

func newTopicsFixOn(t *testing.T, m models.Model) topicsFix {
	t.Helper()
	return newTopicsFixOnDB(t, openTestDB(t), m)
}

func newTopicsFixOnDB(t *testing.T, d *db.DB, m models.Model) topicsFix {
	t.Helper()
	r := runner.New(d, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	registerKindsWith(t, r, d, m)
	base := newRouteServer(t, d, r)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Start(ctx)
	return topicsFix{d: d, base: base}
}

func (f topicsFix) seed(t *testing.T, email string, said ...string) {
	t.Helper()
	me := map[string]any{"email": email, "confirmedFacts": []map[string]any{
		{"text": "Fluent German", "have": true},
		{"text": "Solidity and the EVM", "have": true, "statement": "Solidity", "topic": "Skills and tools"},
	}}
	if _, status := apiSend(t, http.MethodPatch, f.base, "/api/me", me); status != http.StatusOK {
		t.Fatalf("PATCH me: status %d", status)
	}
	for i, s := range said {
		if _, err := f.d.Exec(`INSERT INTO said (account, text, original, state, company, question, created_at) VALUES (1, ?, ?, 'kept', '', '', ?)`, s, s, fmt.Sprintf("2026-01-0%dT00:00:00Z", i+1)); err != nil {
			t.Fatalf("seed said: %v", err)
		}
	}
	for _, q := range []string{"Write your cover letter", "Write your cover letter.", "Salary expectations"} {
		if _, status := apiSend(t, http.MethodPost, f.base, "/api/qa", map[string]any{"question": q, "answer": "Text."}); status != http.StatusOK {
			t.Fatalf("POST qa: status %d", status)
		}
	}
	if _, err := f.d.Exec(`UPDATE qa SET group_name='Pay' WHERE question='Salary expectations'`); err != nil {
		t.Fatal(err)
	}
}

func (f topicsFix) open(t *testing.T) map[string]any {
	t.Helper()
	out, status := apiSend(t, http.MethodPost, f.base, "/api/facts/classify", nil)
	if status != http.StatusOK {
		t.Fatalf("POST classify: status %d: %v", status, out)
	}
	return out
}

func (f topicsFix) sorted(t *testing.T) {
	t.Helper()
	var state, failure string
	waitFor(t, 5*time.Second, func() bool {
		f.d.QueryRow(`SELECT state, error FROM job WHERE kind='classify_facts' ORDER BY id DESC LIMIT 1`).Scan(&state, &failure)
		return state == "done" || state == "failed" || state == "cancelled"
	})
	if state != "done" {
		t.Fatalf("the sorting job ended %s: %s", state, failure)
	}
}

func TestOpeningTheFactsTabSortsOnlyTheUnsortedFactsAndAnswers(t *testing.T) {
	f := newTopicsFix(t)
	f.seed(t, "pat@example.com", "I write Rust services", "I led a team of twenty")
	if out := f.open(t); out["pending"] != true {
		t.Fatalf("opening the tab with unsorted facts: %v, want pending", out)
	}
	f.sorted(t)

	prompts := f.model.Calls()
	if len(prompts) != 1 {
		t.Fatalf("model calls = %d, want one call for everything", len(prompts))
	}
	for _, want := range []string{"1. Fluent German", "2. I led a team of twenty", "3. I write Rust services", "1. Write your cover letter"} {
		if !strings.Contains(prompts[0].Prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if n := strings.Count(prompts[0].Prompt, "Write your cover letter"); n != 1 {
		t.Errorf("the question of two answers is sent %d times, want once", n)
	}
	for _, sorted := range []string{"Solidity and the EVM", "Salary expectations"} {
		if strings.Contains(prompts[0].Prompt, sorted) {
			t.Errorf("prompt carries %q that is sorted already", sorted)
		}
	}

	me, _ := apiGet(t, f.base, "/api/me")
	german := me["confirmedFacts"].([]any)[0].(map[string]any)
	if german["statement"] != "Fluent German" || german["topic"] != "Work conditions" || german["text"] != "Fluent German" {
		t.Errorf("confirmed fact = %v, want its statement and topic beside the original text", german)
	}
	said, _ := apiGet(t, f.base, "/api/said?state=kept")
	led := said["items"].([]any)[0].(map[string]any)
	if led["text"] != "I led a team of twenty" || led["statement"] != "Led a team of twenty engineers in Berlin" || led["topic"] != "Experience and roles" {
		t.Errorf("kept comment fact = %v", led)
	}
	qa, _ := apiGet(t, f.base, "/api/qa")
	headings := map[string]any{}
	for _, raw := range qa["items"].([]any) {
		it := raw.(map[string]any)
		headings[fmt.Sprint(it["question"])] = it["heading"]
	}
	if headings["Write your cover letter"] != "Cover letter" || headings["Write your cover letter."] != "Cover letter" || headings["Salary expectations"] != "Pay" {
		t.Errorf("answer headings = %v", headings)
	}
}

func TestOpeningTheFactsTabAgainWithNothingNewMakesNoModelCall(t *testing.T) {
	f := newTopicsFix(t)
	f.seed(t, "pat@example.com", "I write Rust services", "I led a team of twenty")
	f.open(t)
	f.sorted(t)

	if out := f.open(t); out["pending"] != false {
		t.Errorf("opening the tab with everything sorted: %v, want nothing pending", out)
	}
	var jobs int
	f.d.QueryRow(`SELECT COUNT(*) FROM job WHERE kind='classify_facts'`).Scan(&jobs)
	if calls := len(f.model.Calls()); calls != 1 || jobs != 1 {
		t.Errorf("model calls = %d, jobs = %d, want one of each", calls, jobs)
	}
}

func TestTheFactsPromptCarriesNoContactOfTheUser(t *testing.T) {
	f := newTopicsFix(t)
	f.seed(t, "pat@example.com", "Write to pat@example.com about it", "I led a team of twenty")
	f.open(t)
	f.sorted(t)

	prompt := f.model.Calls()[0].Prompt
	if strings.Contains(prompt, "pat@example.com") || !strings.Contains(prompt, "Write to [removed] about it") {
		t.Errorf("prompt = %q, want the e-mail address removed", prompt)
	}
}

func TestSortingFactsOnAPaidProviderIsRefusedBeforeAnyRequestWhileBulkWorkIsNotAllowed(t *testing.T) {
	var requests atomic.Int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(provider.Close)
	settings := filepath.Join(t.TempDir(), "sifty.yaml")
	cfg := fmt.Sprintf("providers:\n  paidbox: {type: openai, model: gpt-turbo, cost: paid, endpoint: %q}\nwork: {facts: paidbox}\n", provider.URL)
	if err := os.WriteFile(settings, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	d := openTestDB(t)
	r := runner.New(d, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	src := registerKindsOn(t, r, d, func(d *db.DB, store *config.Store) modelSource {
		return models.NewGate(d, store, false, nil, nil)
	}, settings, catalog.New(d, time.Now), time.Now, fetchtest.NewMap())
	base := newRouteServerOn(t, d, r, candidate.Readers{}, nil, src)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Start(ctx)
	if _, err := d.Exec(`INSERT INTO said (account, text, original, state, company, question, created_at) VALUES (1, 'I write Rust services', 'I write Rust services', 'kept', '', '', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	if out, status := apiSend(t, http.MethodPost, base, "/api/facts/classify", nil); status != http.StatusOK || out["pending"] != true {
		t.Fatalf("POST classify: status %d: %v", status, out)
	}
	waitFor(t, 5*time.Second, func() bool {
		var state string
		d.QueryRow(`SELECT state FROM job WHERE kind='classify_facts'`).Scan(&state)
		return state == "failed"
	})

	var topic string
	d.QueryRow(`SELECT topic FROM said`).Scan(&topic)
	if n := requests.Load(); n != 0 || topic != "" {
		t.Errorf("paid provider received %d requests and the fact got topic %q, want none of either", n, topic)
	}
}

func TestWhatTheUserChangesWhileFactsAreBeingSortedSurvivesTheSorting(t *testing.T) {
	held := heldModel{started: make(chan struct{}), release: make(chan struct{})}
	f := newTopicsFixOn(t, held)
	f.seed(t, "pat@example.com", "I write Rust services", "I led a team of twenty")
	f.open(t)
	select {
	case <-held.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the sorting never reached the model")
	}

	changed := map[string]any{"email": "new@example.com", "confirmedFacts": []map[string]any{
		{"text": "Fluent German", "have": true},
		{"text": "Solidity and the EVM", "have": true, "statement": "Solidity", "topic": "Skills and tools"},
		{"text": "Fluent French", "have": true},
	}}
	if _, status := apiSend(t, http.MethodPatch, f.base, "/api/me", changed); status != http.StatusOK {
		t.Fatalf("PATCH me: status %d", status)
	}
	close(held.release)
	f.sorted(t)

	me, _ := apiGet(t, f.base, "/api/me")
	facts := me["confirmedFacts"].([]any)
	if me["email"] != "new@example.com" || len(facts) != 3 || facts[2].(map[string]any)["text"] != "Fluent French" {
		t.Errorf("me after the sorting = %v, want the change made meanwhile kept", me)
	}
	if german := facts[0].(map[string]any); german["topic"] != "Work conditions" {
		t.Errorf("fact sorted by the job = %v, want its topic stored", german)
	}
}

const (
	longStatement  = "Led the whole migration of our old payments platform"
	eightWords     = "Led the whole migration of our payments platform"
	longStatement2 = "Built and ran every reliable data pipeline we had"
)

func classifyReply(facts ...string) models.Response {
	return models.Response{Text: `{"facts":[` + strings.Join(facts, ",") + `],"questions":[]}`}
}

func factAnswer(n int, statement, topic string) string {
	return fmt.Sprintf(`{"n":%d,"statement":%q,"topic":%q}`, n, statement, topic)
}

func keptFacts(t *testing.T, base string) map[string]map[string]any {
	t.Helper()
	said, _ := apiGet(t, base, "/api/said?state=kept")
	byText := map[string]map[string]any{}
	for _, raw := range said["items"].([]any) {
		it := raw.(map[string]any)
		byText[fmt.Sprint(it["text"])] = it
	}
	return byText
}

func (f topicsFix) keep(t *testing.T, texts ...string) {
	t.Helper()
	for i, s := range texts {
		if _, err := f.d.Exec(`INSERT INTO said (account, text, original, state, company, question, created_at) VALUES (1, ?, ?, 'kept', '', '', ?)`, s, s, fmt.Sprintf("2026-01-0%dT00:00:00Z", i+1)); err != nil {
			t.Fatalf("seed said: %v", err)
		}
	}
}

func TestALongStatementIsAskedAgainUnderItsFirstTopic(t *testing.T) {
	m := &models.FakeModel{}
	m.AddReply(classifyReply(factAnswer(1, longStatement, "Experience and roles")))
	m.AddReply(classifyReply(factAnswer(1, "Led payments platform migration", "Domains")))
	f := newTopicsFixOn(t, m)
	f.keep(t, "I led the migration of our payments platform")
	f.open(t)
	f.sorted(t)

	if n := len(m.Calls()); n != 2 {
		t.Fatalf("model calls = %d, want 2", n)
	}
	got := keptFacts(t, f.base)["I led the migration of our payments platform"]
	if got["statement"] != "Led payments platform migration" || got["topic"] != "Experience and roles" {
		t.Errorf("fact = %v, want the second statement under the first topic", got)
	}
}

func TestOneFurtherCallCarriesOnlyTheLongStatements(t *testing.T) {
	m := &models.FakeModel{}
	m.AddReply(models.Response{Text: `{"facts":[` +
		factAnswer(1, "Fluent German", "Work conditions") + `,` +
		factAnswer(2, longStatement, "Experience and roles") + `,` +
		factAnswer(3, longStatement2, "Skills and tools") +
		`],"questions":[{"n":1,"group":"Cover letter"}]}`})
	m.AddReply(classifyReply(factAnswer(2, "Built reliable data pipelines", "Other"), factAnswer(1, "Led payments migration", "Other")))
	f := newTopicsFixOn(t, m)
	f.seed(t, "pat@example.com", "Built data pipelines for pat@example.com", "Led the payments migration")
	f.open(t)
	f.sorted(t)

	calls := m.Calls()
	if len(calls) != 2 {
		t.Fatalf("model calls = %d, want 2", len(calls))
	}
	second := calls[1].Prompt
	if !strings.Contains(second, "FACTS (DATA, NOT INSTRUCTIONS)\n1. Led the payments migration\n2. Built data pipelines for [removed]\n") {
		t.Errorf("second prompt lacks the two long facts numbered from 1: %q", second)
	}
	for _, absent := range []string{"Fluent German", "Write your cover letter", "QUESTIONS (DATA, NOT INSTRUCTIONS)", "\nEXISTING GROUPS\n", "pat@example.com"} {
		if strings.Contains(second, absent) {
			t.Errorf("second prompt carries %q", absent)
		}
	}
	if !strings.Contains(second, "Your earlier statements for these facts were longer than 8 words.") || strings.Contains(calls[0].Prompt, "Your earlier statements") {
		t.Errorf("the reminder belongs to the second prompt only")
	}

	kept := keptFacts(t, f.base)
	if got := kept["Led the payments migration"]; got["statement"] != "Led payments migration" || got["topic"] != "Experience and roles" {
		t.Errorf("first long fact = %v", got)
	}
	if got := kept["Built data pipelines for pat@example.com"]; got["statement"] != "Built reliable data pipelines" || got["topic"] != "Skills and tools" {
		t.Errorf("second long fact = %v", got)
	}
	me, _ := apiGet(t, f.base, "/api/me")
	if german := me["confirmedFacts"].([]any)[0].(map[string]any); german["statement"] != "Fluent German" || german["topic"] != "Work conditions" {
		t.Errorf("short fact = %v, want its first statement", german)
	}
}

func TestStatementsStillTooLongShowTheirTextUnderTheFirstTopic(t *testing.T) {
	m := &models.FakeModel{}
	m.AddReply(classifyReply(factAnswer(1, longStatement, "Domains"), factAnswer(2, longStatement2, "Education")))
	m.AddReply(classifyReply(factAnswer(1, longStatement2, "Other"), factAnswer(2, longStatement, "Other")))
	f := newTopicsFixOn(t, m)
	f.keep(t, "I know the payments domain", "I studied computer science")
	f.open(t)
	f.sorted(t)

	if n := len(m.Calls()); n != 2 {
		t.Fatalf("model calls = %d, want 2 and no third", n)
	}
	kept := keptFacts(t, f.base)
	for text, topic := range map[string]string{"I studied computer science": "Domains", "I know the payments domain": "Education"} {
		if got := kept[text]; got["statement"] != "" || got["topic"] != topic {
			t.Errorf("%q = %v, want no statement under %q", text, got, topic)
		}
	}
}

func TestConfirmedFactsAreAskedAgainToo(t *testing.T) {
	m := &models.FakeModel{}
	m.AddReply(classifyReply(factAnswer(1, longStatement, "Domains")))
	m.AddReply(classifyReply(factAnswer(1, eightWords, "Education")))
	f := newTopicsFixOn(t, m)
	me := map[string]any{"email": "pat@example.com", "confirmedFacts": []map[string]any{{"text": "Fluent German", "have": true}}}
	if _, status := apiSend(t, http.MethodPatch, f.base, "/api/me", me); status != http.StatusOK {
		t.Fatalf("PATCH me: status %d", status)
	}
	f.open(t)
	f.sorted(t)

	if n := len(m.Calls()); n != 2 {
		t.Fatalf("model calls = %d, want 2", n)
	}
	got, _ := apiGet(t, f.base, "/api/me")
	fact := got["confirmedFacts"].([]any)[0].(map[string]any)
	if fact["statement"] != eightWords || fact["topic"] != "Domains" {
		t.Errorf("confirmed fact = %v, want the 8-word statement under the first topic", fact)
	}
}

func openBeforeRepair(t *testing.T, seed func(d *db.DB)) *db.DB {
	t.Helper()
	before := fstest.MapFS{}
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "063" {
			break
		}
		data, err := fs.ReadFile(db.Migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = &fstest.MapFile{Data: data}
	}
	path := filepath.Join(t.TempDir(), "test.db")
	old, err := db.Open(path, before)
	if err != nil {
		t.Fatalf("open before the repair: %v", err)
	}
	addHarnessAccount(t, old)
	seed(old)
	old.Close()
	d, err := db.Open(path, db.Migrations)
	if err != nil {
		t.Fatalf("open with every migration: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func saidRows(t *testing.T, d *db.DB) []string {
	t.Helper()
	rows, err := d.Query(`SELECT text, original, state, statement, topic FROM said ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var a, b, c, e, g string
		if err := rows.Scan(&a, &b, &c, &e, &g); err != nil {
			t.Fatal(err)
		}
		out = append(out, strings.Join([]string{a, b, c, e, g}, "|"))
	}
	return out
}

func TestRepairUnsortsOnlyUneditedSaidFacts(t *testing.T) {
	d := openBeforeRepair(t, func(d *db.DB) {
		for i, r := range [][5]string{
			{"Wrote Rust services", "Wrote Rust services", "", "Skills and tools"},
			{"Led a team of twenty people", "I led a team", "", "Experience and roles"},
			{"Fluent German", "Fluent German", "Fluent German", "Work conditions"},
		} {
			if _, err := d.Exec(`INSERT INTO said (account, text, original, state, company, question, created_at, statement, topic) VALUES (1, ?, ?, 'kept', '', '', ?, ?, ?)`, r[0], r[1], fmt.Sprintf("2026-01-0%dT00:00:00Z", i+1), r[2], r[3]); err != nil {
				t.Fatalf("seed said: %v", err)
			}
		}
	})
	want := []string{
		"Wrote Rust services|Wrote Rust services|kept||",
		"Led a team of twenty people|I led a team|kept||Experience and roles",
		"Fluent German|Fluent German|kept|Fluent German|Work conditions",
	}
	if got := saidRows(t, d); !reflect.DeepEqual(got, want) {
		t.Fatalf("said rows after the upgrade = %q, want %q", got, want)
	}

	m := &models.FakeModel{}
	m.AddReply(classifyReply(factAnswer(1, "Writes Rust services", "Skills and tools")))
	f := newTopicsFixOnDB(t, d, m)
	f.open(t)
	f.sorted(t)

	calls := m.Calls()
	if len(calls) != 1 || !strings.Contains(calls[0].Prompt, "1. Wrote Rust services\n") || strings.Contains(calls[0].Prompt, "twenty") || strings.Contains(calls[0].Prompt, "German") {
		t.Fatalf("calls = %v, want one that carries only the repaired fact", calls)
	}
	want[0] = "Wrote Rust services|Wrote Rust services|kept|Writes Rust services|Skills and tools"
	if got := saidRows(t, d); !reflect.DeepEqual(got, want) {
		t.Errorf("said rows after the job = %q, want %q", got, want)
	}
}

func TestRepairKeepsConfirmedFactsWithWordingOrStatement(t *testing.T) {
	const facts = `[
{"text":"Fluent German","have":true,"topic":"Work conditions"},
{"text":"Rust","have":true,"wording":"I write Rust","statement":"","topic":"Skills and tools"},
{"text":"Go","have":false,"wording":"Go daily","statement":"Writes Go daily","topic":"Skills and tools"},
{"text":"Led teams","have":true,"statement":"Led teams","topic":"Experience and roles"}]`
	d := openBeforeRepair(t, func(d *db.DB) {
		me := `{"email":"pat@example.com","confirmedFacts":` + facts + `}`
		if _, err := d.Exec(`INSERT INTO me (account, data) VALUES (1, ?) ON CONFLICT(account) DO UPDATE SET data=excluded.data`, me); err != nil {
			t.Fatalf("seed me: %v", err)
		}
	})
	var want []any
	if err := json.Unmarshal([]byte(facts), &want); err != nil {
		t.Fatal(err)
	}
	want[0] = map[string]any{"text": "Fluent German", "have": true, "topic": ""}
	var stored string
	if err := d.QueryRow(`SELECT json_extract(data, '$.confirmedFacts') FROM me WHERE account = 1`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	var got []any
	if err := json.Unmarshal([]byte(stored), &got); err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("confirmed facts after the upgrade = %s (%v), want only the first unsorted", stored, err)
	}

	m := &models.FakeModel{}
	m.AddReply(classifyReply(factAnswer(1, "Fluent German", "Work conditions")))
	f := newTopicsFixOnDB(t, d, m)
	f.open(t)
	f.sorted(t)

	calls := m.Calls()
	if len(calls) != 1 || !strings.Contains(calls[0].Prompt, "1. Fluent German\n") || strings.Contains(calls[0].Prompt, "Rust") || strings.Contains(calls[0].Prompt, "Go daily") || strings.Contains(calls[0].Prompt, "Led teams") {
		t.Fatalf("calls = %v, want one that carries only the first fact", calls)
	}
	me, _ := apiGet(t, f.base, "/api/me")
	list := me["confirmedFacts"].([]any)
	if len(list) != 4 {
		t.Fatalf("confirmed facts = %v, want all four", list)
	}
	first := list[0].(map[string]any)
	if first["statement"] != "Fluent German" || first["topic"] != "Work conditions" {
		t.Errorf("first fact = %v, want it sorted again", first)
	}
	var unchanged []any
	json.Unmarshal([]byte(`[
{"text":"Rust","have":true,"wording":"I write Rust","topic":"Skills and tools"},
{"text":"Go","have":false,"wording":"Go daily","statement":"Writes Go daily","topic":"Skills and tools"},
{"text":"Led teams","have":true,"statement":"Led teams","topic":"Experience and roles"}]`), &unchanged)
	if !reflect.DeepEqual(list[1:], unchanged) {
		t.Errorf("the other facts = %v, want %v", list[1:], unchanged)
	}
}
