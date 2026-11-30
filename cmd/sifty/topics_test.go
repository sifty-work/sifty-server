package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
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
{"n":2,"statement":"Led a team of twenty","topic":"Experience and roles"},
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
	d := openTestDB(t)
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
	if led["text"] != "I led a team of twenty" || led["statement"] != "Led a team of twenty" || led["topic"] != "Experience and roles" {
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
