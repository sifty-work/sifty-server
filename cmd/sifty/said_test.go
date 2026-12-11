package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
)

type speaking struct {
	mu      sync.Mutex
	drafts  []string
	revises []string
	reply   string
	noDraft bool
	ranOn   map[string][]string
}

type routed struct {
	speaking *speaking
	store    *config.Store
}

func (r routed) For(kind, _ string, _ ...int64) models.Model { return routedCall{r, kind} }

func (r routed) ForAccount(kind, _ string, _ int64, _ ...int64) models.Model {
	return routedCall{r, kind}
}

func (routed) Ready(string) error { return errors.New("no model chosen") }

func (routed) SearchAllowed(context.Context, string, int64) error { return nil }

func (routed) SearchDone(context.Context, string, string, int64, int64) {}

func (routed) OwnSearch(context.Context, string, int64, int64, string, string) ([]models.SearchHit, error) {
	return nil, nil
}

type routedCall struct {
	routed
	kind string
}

func (c routedCall) Complete(ctx context.Context, req models.Request) (models.Response, error) {
	c.speaking.mu.Lock()
	if c.speaking.ranOn == nil {
		c.speaking.ranOn = map[string][]string{}
	}
	cfg := c.store.Get()
	c.speaking.ranOn[c.kind] = append(c.speaking.ranOn[c.kind], cfg.WorkProviderFor(c.kind))
	c.speaking.mu.Unlock()
	return c.speaking.Complete(ctx, req)
}

const plainRevision = `{"values":["Rewritten."],"note":"Rewrote it.","question":"","facts":[]}`

func (m *speaking) Complete(_ context.Context, r models.Request) (models.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case strings.Contains(r.Prompt, "\nQUESTION OF THE FORM\n"):
		m.revises = append(m.revises, r.Prompt)
		return models.Response{Text: cmp.Or(m.reply, plainRevision)}, nil
	case strings.Contains(r.Prompt, "\nQUESTIONS\n") && !m.noDraft:
		m.drafts = append(m.drafts, r.Prompt)
		return models.Response{Text: `{"answers":[{"key":"story","skip":false,"values":["I built payment systems."],"asks":[],"sources":["Resume · distributed systems"],"note":"","use":""},{"key":"team","skip":false,"values":["Product"],"asks":[],"sources":[],"note":"","use":""}]}`}, nil
	}
	return models.Response{Text: `{"answers":[]}`}, nil
}

func (m *speaking) say(reply string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reply = reply
}

func (m *speaking) lastDraft() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.drafts[len(m.drafts)-1]
}

func (m *speaking) lastRevise() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.revises[len(m.revises)-1]
}

func (m *speaking) revised() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.revises)
}

func speakingFix(t *testing.T) (formFix, *speaking) {
	t.Helper()
	m := &speaking{}
	var store *config.Store
	f := newFormFixOn(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", func(_ *db.DB, s *config.Store) modelSource {
		store = s
		return routed{m, s}
	}, filepath.Join(t.TempDir(), "sifty.yaml"))
	err := store.Update(func(c *config.Config) error {
		c.Providers = map[string]config.ProviderConfig{
			"prep":    {Type: "ollama", Model: "tiny-prep", Cost: "local"},
			"rewrite": {Type: "ollama", Model: "tiny-rewrite", Cost: "local"},
		}
		c.Work = config.WorkConfig{"preparation": "prep", "rewriting": "rewrite"}
		return nil
	})
	if err != nil {
		t.Fatalf("settings: %v", err)
	}
	f.site.answer(200, ashbyForm)
	f.knows(t, knownFact)
	f.shortlist(t)
	f.settled(t)
	return f, m
}

func (f formFix) said(t *testing.T) []map[string]any {
	t.Helper()
	out, status := apiGet(t, f.base, "/api/said?state=proposed,kept")
	if status != http.StatusOK {
		t.Fatalf("GET said: status %d: %v", status, out)
	}
	var items []map[string]any
	for _, raw := range out["items"].([]any) {
		items = append(items, raw.(map[string]any))
	}
	return items
}

func (f formFix) decide(t *testing.T, id any, state string) {
	t.Helper()
	if _, status := apiSend(t, http.MethodPatch, f.base, fmt.Sprintf("/api/said/%.0f", id), map[string]any{"state": state}); status != http.StatusNoContent {
		t.Fatalf("PATCH said to %s: status %d", state, status)
	}
}

func (f formFix) keepFacts(t *testing.T) {
	t.Helper()
	for _, it := range f.said(t) {
		if it["state"] == "proposed" {
			f.decide(t, it["id"], "kept")
		}
	}
}

func ashbyPageOf(n int) string {
	return fmt.Sprintf("https://jobs.ashbyhq.com/acme/%d0000000-0000-4000-8000-000000000000", n)
}

func TestFactsAreKeptSurviveTheirVacancyAndReachAnotherFormsDraftUntilDeletedAndOldestFallOutOfTheLimit(t *testing.T) {
	f, m := speakingFix(t)
	f.revise(t, m, f.vacancy, "I also ran an incident review for a carrier.", factsReply("I also ran an incident review for a carrier, note-said-01."))
	f.keepFacts(t)
	f.revise(t, m, f.vacancy, "Make it shorter.", plainRevision)
	items := f.said(t)
	if len(items) != 1 || items[0]["text"] != "I also ran an incident review for a carrier, note-said-01." || items[0]["company"] != "Stackworks" {
		t.Fatalf("kept words = %v, want the one fact", items)
	}

	if _, status := apiSend(t, http.MethodDelete, f.base, fmt.Sprintf("/api/vacancies/%d?profile=1", f.vacancy), nil); status != http.StatusOK {
		t.Fatalf("delete vacancy: status %d", status)
	}
	if got := f.said(t); len(got) != 1 {
		t.Fatalf("kept words after the vacancy was deleted = %v, want 1", got)
	}

	second := f.another(t, ashbyPageOf(1), "Beta Inc")
	draft := m.lastDraft()
	if !strings.Contains(draft, "\nTHE CANDIDATE'S OWN WORDS\n") || !strings.Contains(draft, "note-said-01") {
		t.Errorf("the drafting prompt of another form must hold the words: %q", draft)
	}

	id := items[0]["id"].(float64)
	if _, status := apiSend(t, http.MethodDelete, f.base, fmt.Sprintf("/api/said/%.0f", id), nil); status != http.StatusNoContent {
		t.Fatalf("DELETE said: status %d", status)
	}
	if _, status := apiSend(t, http.MethodDelete, f.base, fmt.Sprintf("/api/said/%.0f", id), nil); status != http.StatusNotFound {
		t.Errorf("DELETE of an unknown entry: status %d, want 404", status)
	}
	f.another(t, ashbyPageOf(2), "Gamma Inc")
	if draft := m.lastDraft(); strings.Contains(draft, "note-said-01") || strings.Contains(draft, "\nTHE CANDIDATE'S OWN WORDS\n") {
		t.Errorf("a deleted entry reached the next drafting prompt: %q", draft)
	}

	f.revise(t, m, second, "old", factsReply("I note-old "+strings.Repeat("padding ", 800)))
	f.keepFacts(t)
	f.revise(t, m, second, "new", factsReply("I note-new"))
	f.keepFacts(t)
	f.another(t, ashbyPageOf(3), "Delta Inc")
	if draft := m.lastDraft(); !strings.Contains(draft, "note-new") || strings.Contains(draft, "note-old") {
		t.Errorf("the words over the limit must leave the oldest out of the prompt")
	}
}

func TestFactsReachTheModelWithoutTheCandidatesNamesEmailAndPhone(t *testing.T) {
	f, m := speakingFix(t)
	f.send(t, http.MethodPatch, "/api/me", map[string]any{"legalName": "Rowan Quill", "email": "rowan@example.test", "phone": "+000 000 0000"})
	f.revise(t, m, f.vacancy, "I led a migration.", factsReply("I led a migration, note-said-02, and my address is rowan@example.test, I'm Rowan Quill, +000 000 0000."))
	f.keepFacts(t)

	other := f.another(t, ashbyPageOf(1), "Beta Inc")
	f.revise(t, m, other, "Make it shorter.", plainRevision)
	for name, prompt := range map[string]string{"drafting": m.lastDraft(), "revise": m.lastRevise()} {
		if !strings.Contains(prompt, "note-said-02") {
			t.Errorf("the %s prompt lacks the words", name)
		}
		for _, banned := range []string{"rowan@example.test", "+000 000 0000", "Rowan Quill"} {
			if strings.Contains(prompt, banned) {
				t.Errorf("the %s prompt holds %q", name, banned)
			}
		}
	}
}

func TestAnswersAndWordsWrittenForAnotherCompanyReachItsFormsWithoutTheNameAndReachTheSameCompanyUnchanged(t *testing.T) {
	f, m := speakingFix(t)
	acme := f.another(t, ashbyPageOf(1), "Acme Pay Inc.")
	f.saveAnswer(t, acme, "story", []string{"I like Acme Pay's wallet focus, note-qa-acme."})
	f.send(t, http.MethodPost, "/api/qa", map[string]any{"question": "Full name", "answer": "note-qa-name"})
	f.revise(t, m, acme, "ACME PAY Inc. ran my incident review.", factsReply("I confirm ACME PAY Inc. ran my incident review, note-said-acme."))
	f.keepFacts(t)

	beta := f.another(t, ashbyPageOf(2), "Beta Inc")
	f.revise(t, m, beta, "Make it shorter.", plainRevision)
	for name, prompt := range map[string]string{"drafting": m.lastDraft(), "revise": m.lastRevise()} {
		_, prompt, _ = strings.Cut(prompt, "\nVACANCY\nBEGIN ")
		if strings.Contains(strings.ToLower(prompt), "acme pay") {
			t.Errorf("the %s prompt of another company's form holds the name: %q", name, prompt)
		}
		if strings.Contains(prompt, "note-qa-name") {
			t.Errorf("the %s prompt holds an answer to a question that code answers: %q", name, prompt)
		}
		if !strings.Contains(prompt, "[another company]") || !strings.Contains(prompt, "wallet focus, note-qa-acme") || !strings.Contains(prompt, "incident review, note-said-acme") {
			t.Errorf("the %s prompt must hold the entries with the mask in place of the name: %q", name, prompt)
		}
	}

	f.another(t, ashbyPageOf(3), "Acme Pay Inc.")
	_, draft, _ := strings.Cut(m.lastDraft(), "\nVACANCY\nBEGIN ")
	if !strings.Contains(draft, "I like Acme Pay's wallet focus, note-qa-acme.") || !strings.Contains(draft, "I confirm ACME PAY Inc. ran my incident review, note-said-acme.") || strings.Contains(draft, "[another company]") {
		t.Errorf("the drafting prompt of the same company must hold the entries as they are: %q", draft)
	}
}

func TestRevisionFactIsProposedAndReachesDraftsOnlyWhileKept(t *testing.T) {
	f, m := speakingFix(t)
	f.revise(t, m, f.vacancy, "I prefer small teams.", factsReply("I prefer small teams, note-said-03."))
	items := f.said(t)
	if len(items) != 1 || items[0]["state"] != "proposed" {
		t.Fatalf("words after a revision = %v, want the one fact as proposed", items)
	}
	f.another(t, ashbyPageOf(1), "Beta Inc")
	if draft := m.lastDraft(); strings.Contains(draft, "note-said-03") {
		t.Errorf("a proposed fact reached the drafting prompt: %q", draft)
	}

	f.decide(t, items[0]["id"], "kept")
	f.another(t, ashbyPageOf(2), "Gamma Inc")
	if draft := m.lastDraft(); !strings.Contains(draft, "note-said-03") {
		t.Errorf("a kept fact did not reach the drafting prompt: %q", draft)
	}

	f.decide(t, items[0]["id"], "dismissed")
	if got := f.said(t); len(got) != 0 {
		t.Errorf("a dismissed fact is listed: %v", got)
	}
	f.another(t, ashbyPageOf(3), "Delta Inc")
	if draft := m.lastDraft(); strings.Contains(draft, "note-said-03") {
		t.Errorf("a dismissed fact reached the drafting prompt: %q", draft)
	}
}
