package answer_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/formread"
)

type fakeData struct{ known answer.Known }

func (d fakeData) Known(context.Context) (answer.Known, error) { return d.known, nil }

func (fakeData) Vacancy(context.Context, int64) (answer.VacancyFacts, error) {
	return answer.VacancyFacts{}, nil
}

type countingRest struct {
	calls  int
	fields []string
}

func (r *countingRest) Complete(_ context.Context, _ answer.Vacancy, _ answer.Known, f formread.Form, _ answer.Answers) (answer.Answers, error) {
	r.calls++
	out := answer.Answers{}
	for _, fl := range f.Fields {
		r.fields = append(r.fields, fl.ID)
		out[fl.ID] = answer.Answer{Values: []string{"drafted"}, Source: formread.SourceDrafted}
	}
	return out, nil
}

func person() answer.Known {
	return answer.Known{
		Values: map[string][]answer.Value{
			"full_name":  {{Text: "Rowan Quill"}},
			"first_name": {{Text: "Rowan"}},
			"email":      {{Text: "rowan@example.test"}},
			"phone":      {{Text: "+000 000 0000"}},
			"linkedin":   {{Text: "https://linkedin.example.test/in/rowan"}},
		},
		QA: []answer.QA{{Question: "Why do you want to work here?", Answer: "I like the product."}},
	}
}

func run(t *testing.T, known answer.Known, fields []formread.Field, have answer.Answers) (answer.Answers, *countingRest) {
	t.Helper()
	rest := &countingRest{}
	out, err := answer.Coded{Data: fakeData{known}, Rest: rest}.Answer(context.Background(), answer.Vacancy{}, formread.Form{Fields: fields}, have)
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	return out, rest
}

func TestKnownFieldsAreAnsweredByCodeAndNeverReachTheModel(t *testing.T) {
	out, rest := run(t, person(), []formread.Field{
		{ID: "e", Label: "Email*", Kind: "short_text"},
		{ID: "p", Label: "Phone number", Kind: "short_text"},
		{ID: "l", Label: "LinkedIn Profile", Kind: "short_text"},
		{ID: "f", Label: "First Name", Kind: "short_text"},
		{ID: "q", Label: "Why do you want to work here?", Kind: "long_text"},
		{ID: "o", Label: "Describe a hard bug you fixed", Kind: "long_text"},
	}, nil)
	want := map[string]string{"e": "rowan@example.test", "p": "+000 000 0000", "l": "https://linkedin.example.test/in/rowan", "f": "Rowan", "q": "I like the product."}
	for id, v := range want {
		if got := out[id].Values; len(got) != 1 || got[0] != v {
			t.Errorf("field %s = %v, want %q", id, got, v)
		}
	}
	if out["q"].Source != answer.SourceQA || out["e"].Source != answer.SourceMyData {
		t.Errorf("sources: q=%q e=%q", out["q"].Source, out["e"].Source)
	}
	if rest.calls != 1 || strings.Join(rest.fields, ",") != "o" {
		t.Errorf("model got calls=%d fields=%v, want one call with the open question", rest.calls, rest.fields)
	}
}

func TestSensitiveFormFieldsProduceExtensionAnswersAndNeverReachTheModel(t *testing.T) {
	fields := []formread.Field{
		{ID: "g", Label: "Gender", Kind: "choice", Options: []string{"Woman", "Man", "Non-binary", "Prefer not to say"}},
		{ID: "v", Label: "Veteran status", Kind: "choice", Options: []string{"Veteran", "Not a veteran", "Prefer not to say"}},
		{ID: "vc", Label: "VeteranStatus", Kind: "choice", Options: []string{"Veteran", "Not a veteran", "Prefer not to say"}},
		{ID: "d", Label: "Disability status", Kind: "choice", Options: []string{"Yes", "No", "Prefer not to say"}},
	}
	for i, label := range []string{
		"How do you identify? (gender identity)",
		"How do you identify? (race/ethnicity)",
		"Do you have a criminal record?",
	} {
		fields = append(fields, formread.Field{ID: fmt.Sprint("x", i), Label: label, Kind: "choice", Options: []string{"Yes", "No", "Prefer not to say"}})
	}
	out, rest := run(t, person(), fields, nil)
	for _, fl := range fields {
		if len(out[fl.ID].Values) != 0 {
			t.Errorf("field %q: values = %v, want empty (extension or note only)", fl.Label, out[fl.ID].Values)
		}
	}
	if out["g"].ExtensionKey != "gender" {
		t.Errorf("gender field extensionKey = %q, want gender", out["g"].ExtensionKey)
	}
	if out["v"].ExtensionKey != "veteran" {
		t.Errorf("veteran field extensionKey = %q, want veteran", out["v"].ExtensionKey)
	}
	if out["vc"].ExtensionKey != "veteran" {
		t.Errorf("camelCase VeteranStatus extensionKey = %q, want veteran", out["vc"].ExtensionKey)
	}
	if out["d"].ExtensionKey != "disability" {
		t.Errorf("disability field extensionKey = %q, want disability", out["d"].ExtensionKey)
	}
	if rest.calls != 0 {
		t.Errorf("sensitive fields went to the model: %v", rest.fields)
	}
}

func TestAnswerEditedByUserComesBackUnchanged(t *testing.T) {
	edited := answer.Answer{Values: []string{"rowan.work@example.test"}, Source: formread.SourceUser}
	out, _ := run(t, person(), []formread.Field{{ID: "e", Label: "Email", Kind: "short_text"}}, answer.Answers{"e": edited})
	if got := out["e"]; got.Source != formread.SourceUser || len(got.Values) != 1 || got.Values[0] != "rowan.work@example.test" {
		t.Errorf("edited answer = %+v, want it unchanged", got)
	}
}

func TestChoiceWhoseStoredValueMatchesNoOptionGetsNoAnswerAndNote(t *testing.T) {
	known := person()
	known.Values["country"] = []answer.Value{{Text: "Narnia"}}
	out, _ := run(t, known, []formread.Field{{ID: "c", Label: "Country", Kind: "choice", Options: []string{"Germany", "France", "Spain"}}}, nil)
	got := out["c"]
	if len(got.Values) != 0 {
		t.Errorf("answer = %v, want none", got.Values)
	}
	if !strings.Contains(got.Note, "Profile says Narnia") || !strings.Contains(got.Note, "none of the options match") {
		t.Errorf("note = %q", got.Note)
	}
}

func TestCustomControlIsLeftToTheUser(t *testing.T) {
	const note = "Fill this on the form; Sifty cannot read this control."
	custom := func(id, label string) formread.Field {
		return formread.Field{ID: id, Label: label, Kind: formread.KindCustom}
	}
	for _, c := range []struct {
		name      string
		fields    []formread.Field
		drafted   []string
		wantCalls int
	}{
		{"a custom control beside a field the model drafts", []formread.Field{custom("exp", "Experience"), {ID: "story", Label: "Tell us about a hard project", Kind: "long_text"}}, []string{"story"}, 1},
		{"a form of custom controls only", []formread.Field{custom("exp", "Experience"), custom("start", "Tell us about your start date")}, nil, 0},
	} {
		out, rest := run(t, person(), c.fields, nil)
		if rest.calls != c.wantCalls || !slices.Equal(rest.fields, c.drafted) {
			t.Errorf("%s: the model was asked %d times about %v, want %d about %v", c.name, rest.calls, rest.fields, c.wantCalls, c.drafted)
		}
		for _, f := range c.fields {
			if f.Kind == formread.KindCustom && (len(out[f.ID].Values) != 0 || out[f.ID].Note != note) {
				t.Errorf("%s: %s answered %+v, want only the note %q", c.name, f.Label, out[f.ID], note)
			}
		}
	}
}
