package formread_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/formread"
)

const offerJSON = `{"offer":{"title":"Platform Engineer","open_questions":[
 {"id":101,"kind":"infobox","required":false,"body":"<p>Please answer in your own words.</p>","open_question_options":[]},
 {"id":102,"kind":"string","required":true,"body":"Link to your portfolio","open_question_options":[]},
 {"id":103,"kind":"text","required":true,"body":"Describe a system you operated","open_question_options":[]},
 {"id":104,"kind":"single_choice","required":false,"body":"Preferred team","open_question_options":[{"id":1,"body":"Storage"},{"id":2,"body":"Network"}]},
 {"id":105,"kind":"multi_choice","required":false,"body":"Tools you use","open_question_options":[{"id":3,"body":"Terraform"},{"id":4,"body":"Ansible"}]},
 {"id":106,"kind":"salary","required":true,"body":"Expected annual salary","open_question_options":[]},
 {"id":107,"kind":"video","required":false,"body":"Record a short introduction","open_question_options":[]}]}}`

func TestRecruiteeTemplateReadsQuestions(t *testing.T) {
	web := fetchtest.NewMap()
	web.Set("https://acme.recruitee.com/api/offers/platform-engineer", fetchtest.MapEntry{Response: fetch.Response{Status: 200, Body: []byte(offerJSON)}})
	reader := formread.NewReader(web, formread.Embedded())
	form, err := reader.Read(context.Background(), "https://acme.recruitee.com/o/platform-engineer?source=feed")
	if err != nil || form.System != "Recruitee" {
		t.Fatalf("form %+v (%v), want a Recruitee form", form, err)
	}
	type q struct {
		label, kind string
		required    bool
		options     []string
	}
	var got []q
	for _, f := range form.Fields {
		got = append(got, q{f.Label, f.Kind, f.Required, f.Options})
	}
	want := []q{
		{"Link to your portfolio", formread.KindShortText, true, nil},
		{"Describe a system you operated", formread.KindLongText, true, nil},
		{"Preferred team", formread.KindChoice, false, []string{"Storage", "Network"}},
		{"Tools you use", formread.KindMultipleChoice, false, []string{"Terraform", "Ansible"}},
		{"Expected annual salary", "number", true, nil},
	}
	if !slices.EqualFunc(got, want, func(a, b q) bool {
		return a.label == b.label && a.kind == b.kind && a.required == b.required && slices.Equal(a.options, b.options)
	}) {
		t.Errorf("questions %+v, want %+v", got, want)
	}
	if reqs := web.Requests(); !slices.Equal(reqs, []string{"https://acme.recruitee.com/api/offers/platform-engineer"}) {
		t.Errorf("requests %v, want one to the page's own company host", reqs)
	}

	for _, page := range []string{
		"https://evilrecruitee.com/o/platform-engineer",
		"https://acme.recruitee.com.evil.test/o/platform-engineer",
		"https://recruitee.com/o/platform-engineer",
		"https://a.b.recruitee.com/o/platform-engineer",
	} {
		if _, err := reader.Read(context.Background(), page); !errors.Is(err, formread.ErrNoTemplate) {
			t.Errorf("%s: err %v, want no template", page, err)
		}
	}
	if len(web.Requests()) != 1 {
		t.Errorf("requests %v, want none for the refused addresses", web.Requests())
	}
}
