package main

import (
	"fmt"
	"testing"
)

func TestTheSameQuestionSavedOnTwoVacanciesKeepsBothAnswersAndAThirdFormIsOfferedTheNewer(t *testing.T) {
	f, _ := chatFix(t)
	f.shortlist(t)
	f.settled(t)
	beta := f.another(t, ashbyPageOf(1), "Beta Inc")

	f.saveAnswer(t, f.vacancy, "story", []string{"The older answer."})
	f.saveAnswer(t, beta, "story", []string{"The newer answer."})

	byCompany := map[string]map[string]any{}
	for _, raw := range f.qaItems(t) {
		it := raw.(map[string]any)
		byCompany[fmt.Sprint(it["company"])] = it
	}
	if len(byCompany) != 2 {
		t.Fatalf("saved answers = %v, want one row per vacancy", byCompany)
	}
	for company, want := range map[string]string{"Stackworks": "The older answer.", "Beta Inc": "The newer answer."} {
		if it := byCompany[company]; it == nil || it["answer"] != want || it["title"] != "Backend Engineer" {
			t.Errorf("row of %s = %v, want answer %q and the vacancy's title", company, it, want)
		}
	}

	third := f.another(t, ashbyPageOf(2), "Gamma Inc")
	story := f.storyOf(t, third)
	if story["source"] != "qa" || valuesOf(story)[0] != "The newer answer." {
		t.Errorf("a new form was offered %v, want the newest saved answer", story)
	}
}
