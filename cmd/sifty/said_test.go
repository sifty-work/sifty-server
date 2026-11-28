package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/sifty-works/sifty-server/internal/models"
)

type speaking struct {
	mu     sync.Mutex
	drafts []string
	chats  []string
}

func (m *speaking) Complete(_ context.Context, r models.Request) (models.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case strings.Contains(r.Prompt, "\nQUESTIONS OF THE FORM\n"):
		m.chats = append(m.chats, r.Prompt)
		return models.Response{Text: `{"comment":"Done.","field":"","values":[]}`}, nil
	case strings.Contains(r.Prompt, "\nQUESTIONS\n"):
		m.drafts = append(m.drafts, r.Prompt)
		return models.Response{Text: `{"answers":[{"key":"story","skip":false,"values":["I built payment systems."],"evidence":"","note":"","use":""}]}`}, nil
	}
	return models.Response{Text: `{"answers":[]}`}, nil
}

func (m *speaking) lastDraft() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.drafts[len(m.drafts)-1]
}

func (m *speaking) lastChat() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.chats[len(m.chats)-1]
}

func speakingFix(t *testing.T) (formFix, *speaking) {
	t.Helper()
	m := &speaking{}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.site.answer(200, ashbyForm)
	f.shortlist(t)
	f.settled(t)
	return f, m
}

func (f formFix) said(t *testing.T) []map[string]any {
	t.Helper()
	out, status := apiGet(t, f.base, "/api/said")
	if status != http.StatusOK {
		t.Fatalf("GET said: status %d: %v", status, out)
	}
	var items []map[string]any
	for _, raw := range out["items"].([]any) {
		items = append(items, raw.(map[string]any))
	}
	return items
}

func ashbyPageOf(n int) string {
	return fmt.Sprintf("https://jobs.ashbyhq.com/acme/%d0000000-0000-4000-8000-000000000000", n)
}

func TestConversationWordsAreKeptWithoutQuotesSurviveTheirVacancyAndReachAnotherFormsDraftUntilDeletedAndOldestFallOutOfTheLimit(t *testing.T) {
	f, m := speakingFix(t)
	f.chat(t, f.vacancy, "> Q: Tell us about a hard project\n> A: I built payment systems quoted-marker.\n>\n>   Second paragraph quoted-marker.\n\nI also ran an incident review for a carrier, note-said-01.", "story", nil)
	f.chat(t, f.vacancy, "> Q: Why this team?\n> A: quoted-marker again\n>\n> more quoted-marker", "story", nil)
	items := f.said(t)
	if len(items) != 1 || items[0]["text"] != "I also ran an incident review for a carrier, note-said-01." || items[0]["company"] != "Stackworks" {
		t.Fatalf("kept words = %v, want the one message without its quote lines", items)
	}

	if _, status := apiSend(t, http.MethodDelete, f.base, fmt.Sprintf("/api/vacancies/%d?profile=1", f.vacancy), nil); status != http.StatusOK {
		t.Fatalf("delete vacancy: status %d", status)
	}
	if got := f.said(t); len(got) != 1 {
		t.Fatalf("kept words after the vacancy was deleted = %v, want 1", got)
	}

	second := f.another(t, ashbyPageOf(1), "Beta Inc")
	draft := m.lastDraft()
	if !strings.Contains(draft, "\nTHE CANDIDATE'S OWN WORDS\n") || !strings.Contains(draft, "note-said-01") || strings.Contains(draft, "quoted-marker") {
		t.Errorf("the drafting prompt of another form must hold the words and no quote: %q", draft)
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

	f.chat(t, second, "note-old "+strings.Repeat("padding ", 800), "story", nil)
	f.chat(t, second, "note-new", "story", nil)
	f.another(t, ashbyPageOf(3), "Delta Inc")
	if draft := m.lastDraft(); !strings.Contains(draft, "note-new") || strings.Contains(draft, "note-old") {
		t.Errorf("the words over the limit must leave the oldest out of the prompt")
	}
}

func TestConversationWordsReachTheModelWithoutTheCandidatesNamesEmailAndPhone(t *testing.T) {
	f, m := speakingFix(t)
	f.send(t, http.MethodPatch, "/api/me", map[string]any{"legalName": "Rowan Quill", "email": "rowan@example.test", "phone": "+000 000 0000"})
	f.chat(t, f.vacancy, "I'm Rowan Quill, reach me at rowan@example.test or +000 000 0000. I led a migration, note-said-02.", "story", nil)
	if items := f.said(t); len(items) != 1 || !strings.Contains(items[0]["text"].(string), "rowan@example.test") {
		t.Fatalf("the kept words must stay as the user typed them: %v", items)
	}

	other := f.another(t, ashbyPageOf(1), "Beta Inc")
	f.chat(t, other, "Make it shorter.", "story", nil)
	for name, prompt := range map[string]string{"drafting": m.lastDraft(), "conversation": m.lastChat()} {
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
	f.chat(t, acme, "ACME PAY Inc. ran my incident review, note-said-acme.", "story", nil)

	beta := f.another(t, ashbyPageOf(2), "Beta Inc")
	f.chat(t, beta, "Make it shorter.", "story", nil)
	for name, prompt := range map[string]string{"drafting": m.lastDraft(), "conversation": m.lastChat()} {
		_, prompt, _ = strings.Cut(prompt, "\nVACANCY\nTitle:")
		if strings.Contains(strings.ToLower(prompt), "acme pay") {
			t.Errorf("the %s prompt of another company's form holds the name: %q", name, prompt)
		}
		if !strings.Contains(prompt, "[another company]") || !strings.Contains(prompt, "wallet focus, note-qa-acme") || !strings.Contains(prompt, "incident review, note-said-acme") {
			t.Errorf("the %s prompt must hold the entries with the mask in place of the name: %q", name, prompt)
		}
	}

	f.another(t, ashbyPageOf(3), "Acme Pay Inc.")
	_, draft, _ := strings.Cut(m.lastDraft(), "\nVACANCY\nTitle:")
	if !strings.Contains(draft, "I like Acme Pay's wallet focus, note-qa-acme.") || !strings.Contains(draft, "ACME PAY Inc. ran my incident review, note-said-acme.") || strings.Contains(draft, "[another company]") {
		t.Errorf("the drafting prompt of the same company must hold the entries as they are: %q", draft)
	}
}
