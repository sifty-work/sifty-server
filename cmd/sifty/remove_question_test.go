package main

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/formread"
)

const (
	whyRole = "Why do you want this role?"

	removeFailure = "Only a question of a form read from the page can be removed."
)

func (f formFix) removePath(key string) string {
	return fmt.Sprintf("/api/vacancies/%d/application/fields/%s", f.vacancy, key)
}

func (f formFix) stored(t *testing.T) (fields, versions int) {
	t.Helper()
	f.d.QueryRow(`SELECT count(*) FROM application_field WHERE form IN (SELECT id FROM application_form WHERE account=? AND vacancy=?)`, harnessID, f.vacancy).Scan(&fields)
	f.d.QueryRow(`SELECT count(*) FROM answer_version WHERE form IN (SELECT id FROM application_form WHERE account=? AND vacancy=?)`, harnessID, f.vacancy).Scan(&versions)
	return fields, versions
}

func (f formFix) versionsOf(t *testing.T, key string) (n int) {
	t.Helper()
	f.d.QueryRow(`SELECT count(*) FROM answer_version WHERE key=? AND form IN (SELECT id FROM application_form WHERE account=? AND vacancy=?)`, key, harnessID, f.vacancy).Scan(&n)
	return n
}

func (f formFix) labels(t *testing.T) (out []string) {
	t.Helper()
	fields, _ := f.application(t)["fields"].([]any)
	for _, raw := range fields {
		out = append(out, raw.(map[string]any)["label"].(string))
	}
	return out
}

func pastedFormOfFour(t *testing.T) formFix {
	t.Helper()
	m := newBlockedDrafting(map[string]string{whyRole: "Because the work matters."})
	m.release()
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.send(t, http.MethodPatch, "/api/me", map[string]any{"currentLocation": map[string]any{"city": "Lisbon", "country": "Portugal"}})
	f.knows(t, knownFact)
	f.useQuestions(t, pastedQuestion("City"), pastedQuestion("Phone number"), pastedQuestion(whyRole), pastedQuestion(arrangement, "On site", "Hybrid", "Remote"))
	f.prepared(t)
	return f
}

func TestRemovingAPastedQuestionTakesItAndItsAnswerOffTheForm(t *testing.T) {
	t.Run("a removed choice leaves three questions and none of its answer versions, and a reload shows three", func(t *testing.T) {
		f := pastedFormOfFour(t)
		choice := f.keyOf(t, arrangement)
		if f.versionsOf(t, choice) == 0 {
			t.Fatal("the choice has no answer version before removal, want its drafted answer")
		}

		view := f.send(t, http.MethodDelete, f.removePath(choice), nil)
		if fields, _ := view["fields"].([]any); len(fields) != 3 || f.field(t, choice) != nil {
			t.Errorf("view after removal = %v, want the three other questions", view["fields"])
		}
		if n := f.versionsOf(t, choice); n != 0 {
			t.Errorf("answer versions of the removed choice = %d, want 0", n)
		}
		if got := f.labels(t); fmt.Sprint(got) != "[City Phone number "+whyRole+"]" {
			t.Errorf("questions after a reload = %v, want the three that stay", got)
		}
	})

	t.Run("the other questions keep their answers", func(t *testing.T) {
		f := pastedFormOfFour(t)
		before := map[string]string{}
		for _, label := range []string{"City", whyRole} {
			row := f.fieldNamed(t, label)
			before[label] = fmt.Sprint(row["values"], row["source"], row["revision"])
		}
		if before["City"] == "[] 0" || f.fieldNamed(t, whyRole)["source"] != "drafted" {
			t.Fatalf("answers before removal = %v, want City from My data and the card drafted", before)
		}

		f.send(t, http.MethodDelete, f.removePath(f.keyOf(t, arrangement)), nil)
		for label, was := range before {
			row := f.fieldNamed(t, label)
			if now := fmt.Sprint(row["values"], row["source"], row["revision"]); now != was {
				t.Errorf("%q after the removal of another question = %s, want %s", label, now, was)
			}
		}
	})

	t.Run("removing every question leaves no stored form and offers to paste the form", func(t *testing.T) {
		f := pastedFormOfFour(t)
		for _, label := range []string{arrangement, "City", "Phone number", whyRole} {
			f.send(t, http.MethodDelete, f.removePath(f.keyOf(t, label)), nil)
		}
		var forms int
		f.d.QueryRow(`SELECT count(*) FROM application_form WHERE account=? AND vacancy=?`, harnessID, f.vacancy).Scan(&forms)
		fields, versions := f.stored(t)
		if forms != 0 || fields != 0 || versions != 0 {
			t.Errorf("stored after the last removal = %d forms, %d questions, %d answer versions, want none", forms, fields, versions)
		}
		view := f.application(t)
		if fields, _ := view["fields"].([]any); len(fields) != 0 || view["action"] != "Paste the form" {
			t.Errorf("view after the last removal = %v, want no questions and \"Paste the form\"", view)
		}
	})

	t.Run("a form stored by the extension's fill loses a question and gets it back from the next fill", func(t *testing.T) {
		f := newFormFix(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql")
		page := []map[string]any{fillField("city", "City", "short_text"), fillField("phone", "Phone number", "short_text")}
		fillAt(t, f.base, ashbyPage, page...)
		if view := f.application(t); view["system"] != "page" || fmt.Sprint(f.labels(t)) != "[City Phone number]" {
			t.Fatalf("form stored by the fill = %v, want system page with both questions", view)
		}

		f.send(t, http.MethodDelete, f.removePath("phone"), nil)
		if got := f.labels(t); fmt.Sprint(got) != "[City]" {
			t.Errorf("questions after the removal = %v, want only City", got)
		}
		fillAt(t, f.base, ashbyPage, page...)
		if got := f.labels(t); fmt.Sprint(got) != "[City Phone number]" {
			t.Errorf("questions after the next fill = %v, want both again", got)
		}
	})

	refused := func(t *testing.T, f formFix, form formread.Form, keys ...string) {
		t.Helper()
		ctx := context.Background()
		if err := formread.Save(ctx, f.d, harnessID, f.vacancy, form, formread.StateRead, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		var answers []formread.Field
		for _, key := range keys {
			answers = append(answers, formread.Field{ID: key, Values: []string{"Kept: " + key}, Source: formread.SourceDrafted})
		}
		if err := formread.SaveAnswers(ctx, f.d, harnessID, f.vacancy, answers); err != nil {
			t.Fatal(err)
		}
		fieldsBefore, versionsBefore := f.stored(t)
		if versionsBefore != len(keys) {
			t.Fatalf("answer versions before = %d, want %d", versionsBefore, len(keys))
		}
		for _, key := range keys {
			out, status := apiSend(t, http.MethodDelete, f.base, f.removePath(key), nil)
			if status != http.StatusUnprocessableEntity || out["error"] != removeFailure {
				t.Errorf("remove %q: status %d, %v; want 422 with %q", key, status, out, removeFailure)
			}
		}
		if fields, versions := f.stored(t); fields != fieldsBefore || versions != versionsBefore {
			t.Errorf("stored after refusals = %d questions, %d answer versions; want %d and %d", fields, versions, fieldsBefore, versionsBefore)
		}
	}

	t.Run("a form read from an applicant tracking system refuses the call and keeps its questions", func(t *testing.T) {
		f := newFormFix(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql")
		refused(t, f, formread.Form{URL: ashbyPage, System: "ashby", Fields: []formread.Field{
			{ID: "story", Label: "Describe a hard problem you solved", Kind: formread.KindLongText},
			{ID: "team", Label: "Team preference", Kind: formread.KindShortText},
		}}, "story", "team")
	})

	t.Run("an emailed application refuses the call and keeps both questions", func(t *testing.T) {
		f := newFormFix(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql")
		refused(t, f, formread.Form{System: formread.SystemEmail, Fields: []formread.Field{
			{ID: formread.EmailSubject, Label: "E-mail subject", Kind: formread.KindShortText, Required: true},
			{ID: formread.EmailLetter, Label: "E-mail cover letter", Kind: formread.KindLongText, Required: true},
		}}, formread.EmailSubject, formread.EmailLetter)
	})

	t.Run("an unknown key is not found and the form stays", func(t *testing.T) {
		f := pastedFormOfFour(t)
		fieldsBefore, versionsBefore := f.stored(t)
		out, status := apiSend(t, http.MethodDelete, f.base, f.removePath("no-such-question"), nil)
		if status != http.StatusNotFound {
			t.Errorf("remove of an unknown key: status %d, %v; want 404", status, out)
		}
		if fields, versions := f.stored(t); fields != fieldsBefore || versions != versionsBefore {
			t.Errorf("stored after the refusal = %d questions, %d answer versions; want %d and %d", fields, versions, fieldsBefore, versionsBefore)
		}
	})
}
