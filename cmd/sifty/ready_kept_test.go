package main

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/formread"
)

func TestAReadyAnswerIsKeptWhenItsQuestionDisappears(t *testing.T) {
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", noDrafts{})
	ctx := context.Background()
	open := func(id, label string) formread.Field {
		return formread.Field{ID: id, Label: label, Kind: "textarea"}
	}
	first := formread.Form{URL: ashbyPage, System: "ashby", Fields: []formread.Field{open("story", "Describe a hard problem you solved"), open("plans", "Where do you see yourself in five years")}}
	if err := formread.Save(ctx, f.d, harnessID, f.vacancy, first, formread.StateRead, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	drafted := func(id, text string) formread.Field {
		return formread.Field{ID: id, Values: []string{text}, Source: formread.SourceDrafted}
	}
	if err := formread.SaveAnswers(ctx, f.d, harnessID, f.vacancy, []formread.Field{drafted("story", "I rebuilt a ledger."), drafted("plans", "Leading a team.")}); err != nil {
		t.Fatal(err)
	}
	if out, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/fields/story/ready", f.vacancy), map[string]any{"ready": true, "revision": 1}); status != http.StatusOK {
		t.Fatalf("mark ready: status %d: %v", status, out)
	}

	again := formread.Form{URL: ashbyPage, System: "ashby", Fields: []formread.Field{open("why", "Why do you want to join us")}}
	if err := formread.Save(ctx, f.d, harnessID, f.vacancy, again, formread.StateRead, "", time.Now()); err != nil {
		t.Fatal(err)
	}

	kept := map[string]bool{}
	for _, field := range f.application(t)["fields"].([]any) {
		kept[field.(map[string]any)["key"].(string)] = field.(map[string]any)["ready"] == true
	}
	if ready, ok := kept["story"]; !ok || !ready {
		t.Errorf("fields after the question disappeared = %v, want story kept and ready", kept)
	}
	if _, ok := kept["plans"]; ok {
		t.Errorf("fields after the question disappeared = %v, want the unmarked draft dropped", kept)
	}
}
