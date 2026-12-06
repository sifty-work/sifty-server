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
		open("years", "How many years of Go have you used?", formread.KindShortText),
		open("four", "Describe your experience with remote work and time zones", formread.KindLongText),
		open("twelve", "What are your salary expectations and why does this role fit you?", formread.KindLongText),
		open("thirteen", "Tell us about the most complex system you have run", formread.KindLongText),
		open("blank", "Anything else we should know before we meet you", formread.KindShortText),
	}}
	if err := formread.Save(ctx, f.d, harnessID, f.vacancy, form, formread.StateRead, "", time.Now()); err != nil {
		t.Fatal(err)
	}
	long, twelve, thirteen := strings.Repeat("ledger ", 15), strings.Repeat("ledger ", 12), strings.Repeat("ledger ", 13)
	drafted := func(id string, values ...string) formread.Field {
		return formread.Field{ID: id, Values: values, Source: formread.SourceDrafted}
	}
	for _, answers := range [][]formread.Field{
		{drafted("shortened", long), drafted("wordy", long), drafted("picked", "Small, quiet and focused on one product, with long stretches of deep work"),
			drafted("years", "5"), drafted("four", "Remote since 2019 across Europe."), drafted("twelve", twelve), drafted("thirteen", thirteen), drafted("blank")},
		{drafted("shortened", "I rebuilt a ledger.")},
	} {
		if err := formread.SaveAnswers(ctx, f.d, harnessID, f.vacancy, answers); err != nil {
			t.Fatal(err)
		}
	}

	var posted []map[string]any
	for _, fl := range form.Fields {
		posted = append(posted, fillField(fl.ID, fl.Label, fl.Kind, fl.Options...))
	}
	check := func(stage string, wantLong, wantConfirm map[string]bool) {
		t.Helper()
		fill := fillAt(t, f.base, ashbyPage, posted...)
		if fill["form"] != float64(f.vacancy) {
			t.Fatalf("%s: fill of the vacancy's page answered form %v, want %d", stage, fill["form"], f.vacancy)
		}
		view, _ := f.application(t)["fields"].([]any)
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
	wantLong := map[string]bool{"shortened": false, "wordy": true, "picked": false, "years": false, "four": true, "twelve": true, "thirteen": true, "blank": false}
	check("drafted", wantLong,
		map[string]bool{"shortened": true, "wordy": false, "picked": true, "years": true, "four": true, "twelve": true, "thirteen": false, "blank": false})

	confirm := func(key string) {
		f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/application/fields/%s/ready", f.vacancy, key), map[string]any{"ready": true, "revision": f.field(t, key)["revision"]})
	}
	confirm("shortened")
	check("after Confirm", wantLong,
		map[string]bool{"shortened": false, "wordy": false, "picked": true, "years": true, "four": true, "twelve": true, "thirteen": false, "blank": false})

	for _, key := range []string{"picked", "years", "four", "twelve"} {
		confirm(key)
	}
	check("after Confirm all", wantLong, map[string]bool{})
}
