package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func chatFix(t *testing.T) (formFix, *speaking) {
	t.Helper()
	m := &speaking{noDraft: true}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.site.answer(200, ashbyForm)
	return f, m
}

func (f formFix) reviseField(t *testing.T, vacancy int64, key, message, asked string, values []string, revision any) (map[string]any, int) {
	t.Helper()
	return apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/fields/%s/revise", vacancy, key), map[string]any{"message": message, "asked": asked, "values": values, "revision": revision})
}

func (f formFix) revise(t *testing.T, m *speaking, vacancy int64, message, reply string) map[string]any {
	t.Helper()
	m.say(reply)
	field := f.storyOf(t, vacancy)
	var values []string
	for _, v := range field["values"].([]any) {
		values = append(values, v.(string))
	}
	out, status := f.reviseField(t, vacancy, "story", message, "", values, field["revision"])
	if status != http.StatusOK {
		t.Fatalf("revise: status %d: %v", status, out)
	}
	return out
}

func factsReply(facts ...string) string {
	b, _ := json.Marshal(facts)
	return `{"values":[],"note":"","question":"","facts":` + string(b) + `}`
}

func (f formFix) saveAnswer(t *testing.T, vacancy int64, key string, values []string) {
	t.Helper()
	view, _ := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d/application", vacancy))
	var revision any
	for _, raw := range view["fields"].([]any) {
		if fl := raw.(map[string]any); fl["key"] == key {
			revision = fl["revision"]
		}
	}
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/vacancies/%d/application/fields/%s", vacancy, key), map[string]any{"values": values, "revision": revision})
}

func (f formFix) qaItems(t *testing.T) []any {
	t.Helper()
	out, _ := apiGet(t, f.base, "/api/qa")
	items, _ := out["items"].([]any)
	return items
}

func (f formFix) another(t *testing.T, page, company string) int64 {
	t.Helper()
	id := insertFullVacancy(t, f.d, page, "Backend Engineer", company)
	f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", id), map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
	waitFor(t, 5e9, func() bool {
		view, _ := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d/application", id))
		return view["state"] == "ready"
	})
	return id
}

func (f formFix) storyOf(t *testing.T, vacancy int64) map[string]any {
	t.Helper()
	view, _ := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d/application", vacancy))
	for _, raw := range view["fields"].([]any) {
		if fl := raw.(map[string]any); fl["key"] == "story" {
			return fl
		}
	}
	return nil
}

func TestSavingAnOpenAnswerWritesQuestionsAndAnswersAndAnEmptySaveRemovesNothing(t *testing.T) {
	f, _ := chatFix(t)
	f.shortlist(t)
	f.settled(t)

	f.saveAnswer(t, f.vacancy, "story", []string{"First version."})
	f.saveAnswer(t, f.vacancy, "story", []string{"Second version."})

	items := f.qaItems(t)
	if len(items) != 1 {
		t.Fatalf("Q&A items = %v, want one that the second save updated", items)
	}
	if it := items[0].(map[string]any); it["question"] != "Tell us about a hard project" || it["answer"] != "Second version." {
		t.Errorf("item = %v", it)
	}

	f.saveAnswer(t, f.vacancy, "story", []string{})

	if items := f.qaItems(t); len(items) != 1 || items[0].(map[string]any)["answer"] != "Second version." {
		t.Errorf("an empty save changed Q&A: %v", items)
	}
}

func TestAnAnswerNamingItsCompanyIsNotPastedIntoAnotherCompanysForm(t *testing.T) {
	f, _ := chatFix(t)
	acme := f.another(t, "https://jobs.ashbyhq.com/acme/1c2d3e4f-5061-4a7b-8c9d-0e1f2a3b4c5d", "Acme Inc")
	f.saveAnswer(t, acme, "story", []string{"I admire Acme's work and rebuilt its ledger."})

	f.shortlist(t)
	f.settled(t)
	other := f.vacancy
	again := f.another(t, "https://jobs.ashbyhq.com/acme/2d3e4f50-6172-4b8c-9dae-1f2a3b4c5d6e", "Acme Inc")

	if story := f.storyOf(t, other); story == nil || len(story["values"].([]any)) != 0 || story["source"] != "" {
		t.Errorf("another company's form got the answer written for Acme: %v", story)
	}
	if story := f.storyOf(t, again); story == nil || story["source"] != "qa" || story["values"].([]any)[0] != "I admire Acme's work and rebuilt its ledger." {
		t.Errorf("a second form at the same company = %v, want the saved answer from Q&A", story)
	}

	t.Run("an older answer that names no company is used when the newest names another", func(t *testing.T) {
		f, _ := chatFix(t)
		globex := f.another(t, "https://jobs.ashbyhq.com/globex/3e4f5061-7283-4c9d-8ebf-2a3b4c5d6e7f", "Globex LLC")
		f.saveAnswer(t, globex, "story", []string{"I rebuilt a ledger and cut the monthly close from ten days to four."})
		acme := f.another(t, "https://jobs.ashbyhq.com/acme/4f506172-8394-4dae-9fc0-3b4c5d6e7f80", "Acme Inc")
		f.saveAnswer(t, acme, "story", []string{"I admire Acme's work and rebuilt its ledger."})

		f.shortlist(t)
		f.settled(t)

		if story := f.storyOf(t, f.vacancy); story == nil || story["source"] != "qa" || story["values"].([]any)[0] != "I rebuilt a ledger and cut the monthly close from ten days to four." {
			t.Errorf("a third company's form = %v, want the older answer that names no company", story)
		}
	})
}

func valuesOf(fl map[string]any) []string {
	var out []string
	for _, v := range fl["values"].([]any) {
		out = append(out, v.(string))
	}
	return out
}

func TestReviseRewritesInPlaceAsSiftysVersionReturnsThePreviousAnswerAndSavesOnlyTheFactsTheReplyStates(t *testing.T) {
	f, m := speakingFix(t)

	out := f.revise(t, m, f.vacancy, "Make it shorter.", `{"values":["I built payment systems for a carrier."],"note":"Shortened.","question":"","facts":[]}`)

	field := out["field"].(map[string]any)
	if got := valuesOf(field); len(got) != 1 || got[0] != "I built payment systems for a carrier." || field["source"] != "drafted" {
		t.Errorf("field after an instruction = %v, want the new text as Sifty's version", field)
	}
	if out["note"] != "Shortened." || versionLines(field) != "drafted:I built payment systems.|drafted:I built payment systems for a carrier." || field["version"] != float64(1) {
		t.Errorf("note %v, versions %q at %v, want the original and the rewrite with the rewrite current", out["note"], versionLines(field), field["version"])
	}
	if stored := valuesOf(f.storyOf(t, f.vacancy)); len(stored) != 1 || stored[0] != "I built payment systems for a carrier." {
		t.Errorf("stored answer = %v", stored)
	}
	if got := fmt.Sprint(m.ranOn); got != "map[preparation:[prep] rewriting:[rewrite]]" {
		t.Errorf("providers reached = %s, want the drafting on the Preparation provider and the revise on the Rewriting provider only", got)
	}
	if got := f.said(t); len(got) != 0 {
		t.Errorf("an instruction saved %v as the user's words", got)
	}
	if n := m.revised(); n != 1 {
		t.Errorf("model calls for one send = %d, want 1", n)
	}

	out = f.revise(t, m, f.vacancy, "I also ran incident reviews, and I speak Portuguese.", `{"values":["I ran incident reviews for a carrier."],"note":"","question":"","facts":["I ran incident reviews.","I speak Portuguese."]}`)

	facts := out["facts"].([]any)
	if len(facts) != 2 {
		t.Fatalf("facts returned = %v, want 2", facts)
	}
	kept := f.said(t)
	if len(kept) != 2 {
		t.Fatalf("kept words = %v, want the two facts", kept)
	}
	for i, fact := range facts {
		it := fact.(map[string]any)
		if it["id"] == nil || it["id"] == float64(0) || it["company"] != "Stackworks" || it["question"] != "Tell us about a hard project" || it["text"] != []string{"I ran incident reviews.", "I speak Portuguese."}[i] {
			t.Errorf("fact %d = %v", i, it)
		}
	}
	if n := m.revised(); n != 2 {
		t.Errorf("model calls after two sends = %d, want 2", n)
	}

	before := f.storyOf(t, f.vacancy)
	out = f.revise(t, m, f.vacancy, "Add what I did at the carrier.", `{"values":[],"note":"","question":"Which carrier do you mean?","facts":[]}`)
	after := f.storyOf(t, f.vacancy)
	if out["question"] != "Which carrier do you mean?" || after["revision"] != before["revision"] || valuesOf(after)[0] != valuesOf(before)[0] {
		t.Errorf("a question reply = %v, changed the answer from %v to %v", out, before, after)
	}
	m.say(plainRevision)
	apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/fields/story/revise", f.vacancy), map[string]any{"message": "Eight people.", "asked": "Which carrier do you mean?", "askedAbout": "Add what I did at the carrier.", "values": valuesOf(after), "revision": after["revision"]})
	if prompt := m.lastRevise(); !strings.Contains(prompt, "The candidate wrote: Add what I did at the carrier.\nYou asked: Which carrier do you mean?\nThe candidate answers: Eight people.") {
		t.Errorf("the question the model asked and the message it was about did not reach the next prompt: %q", prompt)
	}

	out = f.revise(t, m, f.vacancy, "Shorter, and add the team size.", `{"values":["I led payments at a carrier."],"note":"Shortened.","question":"How many people were on the team?","facts":[]}`)
	if got := valuesOf(f.storyOf(t, f.vacancy)); out["question"] != "How many people were on the team?" || len(got) != 1 || got[0] != "I led payments at a carrier." {
		t.Errorf("a rewrite with a question = %v, stored %v, want the rewrite applied and the question returned", out, got)
	}

	f.saveAnswer(t, f.vacancy, "story", []string{"My own words."})
	own := f.storyOf(t, f.vacancy)
	out = f.revise(t, m, f.vacancy, "Do not mention their mission.", `{"values":["My own words."],"note":"It does not mention their mission.","question":"","facts":[]}`)
	if now := f.storyOf(t, f.vacancy); out["note"] != "It does not mention their mission." || now["source"] != "user" || now["revision"] != own["revision"] {
		t.Errorf("a reply that changed nothing = %v, left %v, want its note and the user's own answer untouched", out, now)
	}

	m.say(`{"values":["  "],"note":"Shortened.","question":"","facts":[]}`)
	if out, status := f.reviseField(t, f.vacancy, "story", "Shorter.", "", []string{"My own words."}, own["revision"]); status != http.StatusUnprocessableEntity {
		t.Errorf("a reply whose text was discarded = %d %v, want 422 and no note", status, out)
	}
}

func TestReviseWithAStaleRevisionIsRefusedAndTheModelIsNotCalled(t *testing.T) {
	f, m := speakingFix(t)
	stale := f.storyOf(t, f.vacancy)["revision"]
	f.saveAnswer(t, f.vacancy, "story", []string{"Newer text."})

	out, status := f.reviseField(t, f.vacancy, "story", "Make it shorter.", "", []string{"I built payment systems."}, stale)

	if status != http.StatusConflict {
		t.Errorf("status = %d, want 409: %v", status, out)
	}
	if n := m.revised(); n != 0 {
		t.Errorf("the model was called %d time(s) for a stale revision", n)
	}
	if got := valuesOf(f.storyOf(t, f.vacancy)); len(got) != 1 || got[0] != "Newer text." {
		t.Errorf("the newer answer became %v", got)
	}
}

func versionLines(field map[string]any) string {
	var lines []string
	for _, raw := range field["versions"].([]any) {
		v := raw.(map[string]any)
		lines = append(lines, fmt.Sprintf("%s:%s", v["source"], v["values"].([]any)[0]))
	}
	return strings.Join(lines, "|")
}

func TestSwitchingVersionRestoresSiftysVersionAsSiftysAndTheUsersAsTheUsersAndWritesQuestionsAndAnswersOnlyForTheUsers(t *testing.T) {
	f, m := speakingFix(t)
	path := fmt.Sprintf("/api/vacancies/%d/application/fields/story", f.vacancy)
	f.saveAnswer(t, f.vacancy, "story", []string{"My own text."})
	f.revise(t, m, f.vacancy, "Make it shorter.", plainRevision)
	rewritten := f.storyOf(t, f.vacancy)
	if got := versionLines(rewritten); got != "drafted:I built payment systems.|user:My own text.|drafted:Rewritten." || rewritten["version"] != float64(2) {
		t.Fatalf("versions = %q at %v", got, rewritten["version"])
	}

	f.send(t, http.MethodPost, path+"/version", map[string]any{"version": 0, "revision": rewritten["revision"]})

	restored := f.storyOf(t, f.vacancy)
	if got := valuesOf(restored); len(got) != 1 || got[0] != "I built payment systems." || restored["source"] != "drafted" || restored["version"] != float64(0) {
		t.Errorf("after switching to Sifty's version = %v", restored)
	}
	if items := f.qaItems(t); len(items) != 1 || items[0].(map[string]any)["answer"] != "My own text." {
		t.Errorf("switching to Sifty's version wrote Questions & Answers: %v", items)
	}
	if n := m.revised(); n != 1 {
		t.Errorf("model calls = %d, want only the revise", n)
	}

	stale := restored["revision"]
	f.send(t, http.MethodPost, path+"/version", map[string]any{"version": 1, "revision": stale})
	mine := f.storyOf(t, f.vacancy)
	if got := valuesOf(mine); got[0] != "My own text." || mine["source"] != "user" || mine["version"] != float64(1) || len(mine["versions"].([]any)) != 3 {
		t.Errorf("after switching to the user's version = %v", mine)
	}

	out, status := apiSend(t, http.MethodPost, f.base, path+"/version", map[string]any{"version": 2, "revision": stale})
	if status != http.StatusConflict {
		t.Errorf("a switch with a stale revision: status %d, want 409: %v", status, out)
	}
	if again := f.storyOf(t, f.vacancy); again["revision"] != mine["revision"] || valuesOf(again)[0] != "My own text." {
		t.Errorf("a refused switch changed the field: %v", again)
	}
}

func TestRevisePromptHoldsTheOneQuestionTheAnswerOnScreenAndTheUsersWordsWithAnotherCompanyMasked(t *testing.T) {
	f, m := speakingFix(t)
	f.send(t, http.MethodPatch, "/api/me", map[string]any{"legalName": "Rowan Quill", "email": "rowan@example.test", "phone": "+000 000 0000"})
	doc := f.send(t, http.MethodPost, "/api/documents", map[string]any{"name": "cv.txt", "text": "Rowan Quill\nrowan@example.test | +000 000 0000\nPayment systems engineer with unique-evidence-marker."})
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/documents/%.0f", doc["id"]), map[string]any{"evidence": true})
	acme := f.another(t, ashbyPageOf(1), "Acme Pay Inc.")
	f.revise(t, m, acme, "ACME PAY Inc. ran my incident review.", factsReply("I confirm ACME PAY Inc. ran my incident review, note-said-acme."))
	f.keepFacts(t)
	beta := f.another(t, ashbyPageOf(2), "Beta Inc")
	f.saveAnswer(t, beta, "story", []string{"On-screen-marker."})

	story := f.storyOf(t, beta)
	m.say(plainRevision)
	f.reviseField(t, beta, "story", "Shorter, note-01. Write to rowan@example.test or +000 000 0000, I'm Rowan Quill.", "", []string{"On-screen-marker."}, story["revision"])

	prompt := m.lastRevise()
	for _, want := range []string{"Tell us about a hard project", "On-screen-marker.", "note-01", "unique-evidence-marker", "[another company]", "incident review, note-said-acme"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, banned := range []string{"Team preference", "Product", "rowan@example.test", "+000 000 0000", "Rowan Quill", "Acme Pay"} {
		if strings.Contains(prompt, banned) {
			t.Errorf("prompt holds %q", banned)
		}
	}
}

func TestAnAnswerMarkedReadyIsRefusedOnAStaleRevisionAndClearedByEveryNewAnswer(t *testing.T) {
	f, m := chatFix(t)
	f.shortlist(t)
	f.settled(t)
	path := fmt.Sprintf("/api/vacancies/%d/application/fields/story", f.vacancy)
	qa := func(answer string) {
		f.send(t, http.MethodPost, "/api/qa", map[string]any{"question": "Tell us about a hard project", "answer": answer})
		f.retry(t)
	}
	mark := func(revision any) (map[string]any, int) {
		return apiSend(t, http.MethodPost, f.base, path+"/ready", map[string]any{"ready": true, "revision": revision})
	}
	readyNow := func() bool { return f.storyOf(t, f.vacancy)["ready"] == true }

	qa("First answer.")
	story := f.storyOf(t, f.vacancy)
	if out, status := mark(story["revision"].(float64) - 1); status != http.StatusConflict {
		t.Errorf("marking ready on a stale revision: status %d, want 409: %v", status, out)
	}
	if readyNow() {
		t.Errorf("a refused mark changed the field")
	}
	f.send(t, http.MethodPost, path+"/ready", map[string]any{"ready": true, "revision": story["revision"]})
	if !readyNow() {
		t.Fatalf("the field is not ready after marking")
	}

	qa("Second answer.")
	if story = f.storyOf(t, f.vacancy); valuesOf(story)[0] != "Second answer." {
		t.Fatalf("the saved answer did not reach the form: %v", story)
	}
	if readyNow() {
		t.Errorf("a preparation that wrote a new answer left it ready")
	}

	f.send(t, http.MethodPost, path+"/ready", map[string]any{"ready": true, "revision": story["revision"]})
	f.revise(t, m, f.vacancy, "Make it shorter.", plainRevision)
	if readyNow() {
		t.Errorf("a revise left the answer ready")
	}

	story = f.storyOf(t, f.vacancy)
	f.send(t, http.MethodPost, path+"/ready", map[string]any{"ready": true, "revision": story["revision"]})
	if !readyNow() {
		t.Fatal("the rewritten answer could not be marked ready")
	}
	f.send(t, http.MethodPost, path+"/version", map[string]any{"version": 0, "revision": story["revision"]})
	if readyNow() {
		t.Errorf("a version switch left the answer ready")
	}
}

func TestReviseKeepsOnlyFirstPersonEnglishAndRussianFactsFromTheReply(t *testing.T) {
	f, m := speakingFix(t)

	f.revise(t, m, f.vacancy, "Make it shorter and mention the ledger work. Ich habe ein Ledger gebaut.", factsReply("Make it shorter and mention X", "Ich habe ein Ledger gebaut.", "I led the ledger migration.", "У меня была команда из восьми человек.", "Мы построили биллинг."))

	kept := f.said(t)
	texts := map[any]bool{}
	for _, k := range kept {
		texts[k["text"]] = true
	}
	if len(kept) != 2 || !texts["I led the ledger migration."] || !texts["У меня была команда из восьми человек."] {
		t.Errorf("kept words = %v, want only the first-person English and Russian facts", kept)
	}
}
