package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type extracting struct{ calls atomic.Int32 }

func (m *extracting) Complete(_ context.Context, r models.Request) (models.Response, error) {
	if strings.Contains(r.Prompt, "\nPASTED FORM\n") {
		m.calls.Add(1)
		return models.Response{Text: `{"questions":[{"label":"Tell us about a project","required":true,"options":[]}]}`}, nil
	}
	return models.Response{Text: `{"answers":[]}`}, nil
}

func (f formFix) paste(t *testing.T, text string) []map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"text": text})
	resp, err := http.Post(f.base+fmt.Sprintf("/api/vacancies/%d/application/paste", f.vacancy), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []map[string]any
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil {
		t.Fatalf("paste: status %d", resp.StatusCode)
	}
	return out
}

func TestPastedFormCallsTheModelOnlyWhenCodeFindsNoQuestion(t *testing.T) {
	m := &extracting{}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)

	if found := f.paste(t, "Apply\nWhy do you want to join? *\nBecause\nOption A\nOption B\nSubmit application"); len(found) != 1 || len(found[0]["options"].([]any)) != 3 {
		t.Fatalf("questions found by code: %v", found)
	}
	if n := m.calls.Load(); n != 0 {
		t.Fatalf("model calls when code found a question = %d, want 0", n)
	}

	if found := f.paste(t, "We are looking for someone who loves payments."); len(found) != 1 || found[0]["label"] != "Tell us about a project" {
		t.Fatalf("questions found by the model: %v", found)
	}
	if n := m.calls.Load(); n != 1 {
		t.Fatalf("model calls when code found no question = %d, want 1", n)
	}
}

func TestPasteIsRefusedForAFormReadFromAnotherSystem(t *testing.T) {
	m := &extracting{}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	read := formread.Form{URL: ashbyPage, System: "ashby", Fields: []formread.Field{{ID: "story", Label: "Describe a hard problem you solved", Kind: "textarea"}}}
	if err := formread.Save(context.Background(), f.d, harnessID, f.vacancy, read, formread.StateRead, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	want := "This form was read from ashby; Paste is only for a form that could not be read."

	pasted, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/paste", f.vacancy), map[string]any{"text": "We are looking for someone who loves payments."})
	if status != http.StatusUnprocessableEntity || pasted["error"] != want || m.calls.Load() != 0 {
		t.Errorf("paste: status %d, %v, model calls %d; want 422 with the sentence and no model call", status, pasted, m.calls.Load())
	}
	stored, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/questions", f.vacancy), []map[string]any{{"label": "Tell us about a project", "required": true, "options": []string{}}})
	if status != http.StatusUnprocessableEntity || stored["error"] != want {
		t.Errorf("questions: status %d, %v; want 422 with the sentence", status, stored)
	}
	if fields, _ := f.application(t)["fields"].([]any); len(fields) != 1 {
		t.Errorf("fields after a refused paste = %v, want the one read field", fields)
	}
	var queued int
	f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='answer_stored' AND subject=?`, runner.JobSubject(harnessID, f.vacancy)).Scan(&queued)
	if queued != 0 {
		t.Errorf("answer_stored jobs after a refused paste = %d, want 0", queued)
	}
}
