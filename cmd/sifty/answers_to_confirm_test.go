package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/formread"
)

func TestViewAndFillAgreeOnAnswersToConfirm(t *testing.T) {
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", noDrafts{})
	ctx := context.Background()
	open := func(id, label, kind string, options ...string) formread.Field {
		return formread.Field{ID: id, Label: label, Kind: kind, Options: append([]string{}, options...)}
	}
	form := formread.Form{URL: ashbyPage, System: "ashby", Fields: []formread.Field{
		open("shortened", "Describe a hard problem you solved", formread.KindShortText),
		open("wordy", "Where do you see yourself in five years", formread.KindShortText),
		open("picked", "Which kind of team suits you", formread.KindChoice, "Small, quiet and focused on one product, with long stretches of deep work", "Large"),
	}}
	if err := formread.Save(ctx, f.d, harnessID, f.vacancy, form, formread.StateRead, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("ledger ", 15)
	drafted := func(id string, values ...string) formread.Field {
		return formread.Field{ID: id, Values: values, Source: formread.SourceDrafted}
	}
	for _, answers := range [][]formread.Field{
		{drafted("shortened", long), drafted("wordy", long), drafted("picked", "Small, quiet and focused on one product, with long stretches of deep work")},
		{drafted("shortened", "I rebuilt a ledger.")},
	} {
		if err := formread.SaveAnswers(ctx, f.d, harnessID, f.vacancy, answers); err != nil {
			t.Fatal(err)
		}
	}

	check := func(stage string, wantLong, wantConfirm map[string]bool) {
		t.Helper()
		view, _ := f.application(t)["fields"].([]any)
		fill, _ := apiGet(t, f.base, fmt.Sprintf("/api/extension/fill/%d", f.vacancy))
		inFill := map[string]bool{}
		for _, raw := range fill["answers"].([]any) {
			a := raw.(map[string]any)
			inFill[a["key"].(string)], _ = a["confirm"].(bool)
		}
		for _, raw := range view {
			fl := raw.(map[string]any)
			key := fl["key"].(string)
			if fl["long"] != wantLong[key] || fl["confirm"] != wantConfirm[key] || inFill[key] != wantConfirm[key] {
				t.Errorf("%s: %s: view long=%v confirm=%v, fill confirm=%v; want long=%v confirm=%v in both", stage, key, fl["long"], fl["confirm"], inFill[key], wantLong[key], wantConfirm[key])
			}
		}
	}
	check("drafted",
		map[string]bool{"shortened": false, "wordy": true, "picked": false},
		map[string]bool{"shortened": true, "wordy": false, "picked": true})

	view := f.field(t, "shortened")
	f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/application/fields/shortened/ready", f.vacancy), map[string]any{"ready": true, "revision": view["revision"]})
	check("after Confirm",
		map[string]bool{"shortened": false, "wordy": true, "picked": false},
		map[string]bool{"shortened": false, "wordy": false, "picked": true})
}
