package main

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/formread"
)

func TestAnAnsweredQuestionWhoseOptionsChangedIsMarkedUntilTheAnswerChanges(t *testing.T) {
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", noDrafts{})
	ctx := context.Background()
	team := func(options ...string) formread.Form {
		return formread.Form{URL: ashbyPage, System: "ashby", Fields: []formread.Field{{ID: "team", Label: "Which team interests you most", Kind: "choice", Options: options}}}
	}
	if err := formread.Save(ctx, f.d, harnessID, f.vacancy, team("Payments", "Risk"), formread.StateRead, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := formread.SaveAnswers(ctx, f.d, harnessID, f.vacancy, []formread.Field{{ID: "team", Values: []string{"Payments"}, Source: formread.SourceDrafted}}); err != nil {
		t.Fatal(err)
	}
	if out, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/fields/team/ready", f.vacancy), map[string]any{"ready": true, "revision": 1}); status != http.StatusOK {
		t.Fatalf("mark ready: status %d: %v", status, out)
	}

	if err := formread.Save(ctx, f.d, harnessID, f.vacancy, team("Risk", "Growth"), formread.StateRead, "", time.Now()); err != nil {
		t.Fatal(err)
	}

	fields, _ := f.application(t)["fields"].([]any)
	if len(fields) != 1 {
		t.Fatalf("fields = %v, want the team question", fields)
	}
	if got := fields[0].(map[string]any); got["changed"] != true || got["ready"] != false {
		t.Errorf("field after its options changed = changed %v, ready %v; want marked and no longer ready", got["changed"], got["ready"])
	}
}
