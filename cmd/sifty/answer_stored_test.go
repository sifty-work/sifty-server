package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/formread"
)

func TestPastedQuestionsAreAnsweredWhileTheFormIsStillBeingRead(t *testing.T) {
	f := newFormFix(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql")
	f.site.answer(200, ashbyForm)
	release, asked := f.site.holdData()
	f.send(t, http.MethodPatch, "/api/me", map[string]any{"legalName": "Rowan Quill"})
	f.shortlist(t)
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the form was not requested")
	}

	body := []map[string]any{{"label": "Name", "required": true, "options": []string{}}}
	if out, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/questions", f.vacancy), body); status != http.StatusOK {
		t.Fatalf("store questions: status %d: %v", status, out)
	}
	jobs := func(kind, state string) (n int) {
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind=? AND subject=? AND state=?`, kind, formread.JobSubject(harnessID, f.vacancy), state).Scan(&n)
		return n
	}
	waitFor(t, 5*time.Second, func() bool { return jobs("answer_stored", "done") == 1 })
	if n := jobs("prepare", "running"); n != 1 {
		t.Fatalf("running reading jobs = %d, want 1 while the page is held", n)
	}
	stored, _ := apiGet(t, f.base, fmt.Sprintf("/api/extension/fill/%d", f.vacancy))
	if answers, _ := stored["answers"].([]any); len(answers) != 1 || answers[0].(map[string]any)["value"] != "Rowan Quill" {
		t.Fatalf("answers before the page was read = %v, want the pasted question answered", stored["answers"])
	}

	release()
	waitFor(t, 5*time.Second, func() bool { return jobs("prepare", "done") == 1 })
	if fields, _ := f.application(t)["fields"].([]any); len(fields) != 3 || fields[2].(map[string]any)["label"] != "Tell us about a hard project" {
		t.Errorf("fields after reading = %v, want the questions of the read form", fields)
	}
}
