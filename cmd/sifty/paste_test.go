package main

import (
	"context"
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
