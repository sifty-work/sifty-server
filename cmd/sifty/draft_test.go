package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
)

type drafting struct {
	mu      sync.Mutex
	prompts []string
	team    string
	empty   bool
	note    string
}

func (m *drafting) Complete(_ context.Context, r models.Request) (models.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !strings.Contains(r.Prompt, "\nQUESTIONS\n") {
		return models.Response{Text: `{"answers":[]}`}, nil
	}
	m.prompts = append(m.prompts, r.Prompt)
	story := `"I built payment systems."`
	if m.empty && len(m.prompts) <= 5 {
		story = ""
	}
	return models.Response{Text: fmt.Sprintf(`{"answers":[
{"key":"story","skip":false,"values":[`+story+`],"asks":["Distributed systems"],"sources":["Vacancy · distributed systems","Resume · Quantum chef","Resume · distributed systems"],"note":%q,"use":""},
{"key":"team","skip":false,"values":[%q],"asks":[],"sources":[],"note":"","use":""},
{"key":"mailbox","skip":false,"values":["wrong@example.test"],"asks":[],"sources":[],"note":"","use":"email"}]}`, m.note, m.team)}, nil
}

func (m *drafting) asked() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.prompts...)
}

func (f formFix) send(t *testing.T, method, path string, payload any) map[string]any {
	t.Helper()
	out, status := apiSend(t, method, f.base, path, payload)
	if status != http.StatusOK {
		t.Fatalf("%s %s: status %d: %v", method, path, status, out)
	}
	return out
}

func (f formFix) field(t *testing.T, key string) map[string]any {
	t.Helper()
	fields, _ := f.application(t)["fields"].([]any)
	for _, raw := range fields {
		if fl := raw.(map[string]any); fl["key"] == key {
			return fl
		}
	}
	return nil
}

func (f formFix) retry(t *testing.T) map[string]any {
	t.Helper()
	f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/application/retry", f.vacancy), nil)
	return f.settled(t)
}

const mailboxEntry = `,
{"id":"e5","field":{"path":"mailbox","title":"Which email address can we write to?","type":"String"},"isRequired":false,"isHidden":null}
]}]}}}}`

func draftingFix(t *testing.T, team string) (formFix, *drafting) {
	t.Helper()
	m := &drafting{team: team}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.site.answer(200, strings.TrimSuffix(ashbyForm, "\n]}]}}}}")+mailboxEntry)
	f.send(t, http.MethodPatch, "/api/me", map[string]any{"email": "rowan@example.test"})
	return f, m
}

func TestDraftingPromptHoldsEvidenceAnswersAndVacancyButNoContacts(t *testing.T) {
	f, m := draftingFix(t, "Platform")
	f.send(t, http.MethodPatch, "/api/me", map[string]any{
		"legalName": "Rowan Quill", "email": "rowan@example.test", "phone": "+000 000 0000",
		"linkedin": "https://linkedin.example.test/in/rowan",
	})
	doc := f.send(t, http.MethodPost, "/api/documents", map[string]any{"name": "cv.txt", "text": "Rowan Quill\nrowan@example.test | +000 000 0000\nPayment systems engineer with unique-evidence-marker."})
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/documents/%.0f", doc["id"]), map[string]any{"evidence": true})
	f.send(t, http.MethodPost, "/api/qa", map[string]any{"question": "Why do you like hard problems?", "answer": "Because of unique-qa-marker, reach me at rowan@example.test."})
	f.shortlist(t)
	f.settled(t)

	prompts := m.asked()
	if len(prompts) != 1 {
		t.Fatalf("drafting calls = %d, want 1", len(prompts))
	}
	for _, want := range []string{"unique-evidence-marker", "unique-qa-marker", "distributed systems", "Backend Engineer", "Stackworks", "Tell us about a hard project"} {
		if !strings.Contains(prompts[0], want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	stored, _ := apiGet(t, f.base, fmt.Sprintf("/api/extension/fill/%d", f.vacancy))
	var mailbox map[string]any
	for _, raw := range stored["answers"].([]any) {
		if a := raw.(map[string]any); a["key"] == "mailbox" {
			mailbox = a
		}
	}
	listed := f.field(t, "mailbox")
	if mailbox["value"] != "rowan@example.test" || mailbox["source"] != "my_data" || listed == nil || fmt.Sprint(listed["values"]) != "[rowan@example.test]" {
		t.Errorf("a field the model named as the email = %v (listed: %v), want the My data value, listed with it", mailbox, listed)
	}
	name := f.field(t, "_systemfield_name")
	if name == nil || fmt.Sprint(name["values"]) != "[Rowan Quill]" {
		t.Fatalf("name field = %v, want it listed with the My data value", name)
	}
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/vacancies/%d/application/fields/_systemfield_name", f.vacancy), map[string]any{"values": []string{"Rowan Q. Quill"}, "revision": name["revision"]})
	if edited := f.field(t, "_systemfield_name"); edited == nil || fmt.Sprint(edited["values"]) != "[Rowan Q. Quill]" || edited["source"] != "user" {
		t.Errorf("a My data answer edited on the page = %v, want it listed with the new value and source user", edited)
	}
	for _, banned := range []string{"rowan@example.test", "+000 000 0000", "Rowan Quill", "linkedin.example.test"} {
		if strings.Contains(prompts[0], banned) {
			t.Errorf("prompt holds %q", banned)
		}
	}
}

func TestDraftedChoiceOutsideTheOptionsIsClearedAndAnswersFromMyDataAreListedBesideTheOpenQuestions(t *testing.T) {
	f, _ := draftingFix(t, "Marketing")
	f.shortlist(t)
	view := f.settled(t)

	want := []string{
		"team|Team preference|choice|false|Platform,Product",
		"story|Tell us about a hard project|long_text|true|",
		"mailbox|Which email address can we write to?|short_text|false|",
	}
	if got := fieldLines(view); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("listed fields = %q, want the open questions and the answers from My data %q", got, want)
	}
	team := f.field(t, "team")
	if vals, _ := team["values"].([]any); len(vals) != 0 || team["source"] != "" || team["note"] == "" {
		t.Errorf("a drafted choice outside the options was kept: %v", team)
	}
	story := f.field(t, "story")
	if vals, _ := story["values"].([]any); len(vals) != 1 || vals[0] != "I built payment systems." || story["source"] != "drafted" || fmt.Sprint(story["asks"], story["sources"]) != "[Distributed systems] [Vacancy · distributed systems]" {
		t.Errorf("story = %v", story)
	}
}

func TestSecondPreparationDoesNotDraftAgainAndKeepsTheUsersEdit(t *testing.T) {
	f, m := draftingFix(t, "Platform")
	f.shortlist(t)
	f.settled(t)
	story := f.field(t, "story")
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/vacancies/%d/application/fields/story", f.vacancy), map[string]any{"values": []string{"My own words."}, "revision": story["revision"]})

	f.retry(t)

	if n := len(m.asked()); n != 1 {
		t.Errorf("drafting calls = %d after a second preparation, want 1", n)
	}
	if vals, _ := f.field(t, "story")["values"].([]any); len(vals) != 1 || vals[0] != "My own words." {
		t.Errorf("story = %v, want the user's edit", vals)
	}
	if vals, _ := f.field(t, "team")["values"].([]any); len(vals) != 1 || vals[0] != "Platform" {
		t.Errorf("team = %v, want the drafted choice kept", vals)
	}
}

const residenceForm = `{"data":{"jobPosting":{"applicationForm":{"sections":[{"fieldEntries":[
{"id":"e1","field":{"path":"sponsor","title":"Will you require employer sponsorship to work in the country where you currently reside?","type":"Boolean"},"isRequired":true,"isHidden":null}
]}]}}}}`

func TestSponsorshipQuestionAboutTheCountryOfResidenceUsesTheLocationInMyData(t *testing.T) {
	for _, c := range []struct {
		residence string
		want      string
	}{{"Germany", "No"}, {"Japan", ""}, {"Canada", ""}} {
		t.Run(c.residence, func(t *testing.T) {
			f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", noDrafts{})
			f.site.answer(200, residenceForm)
			f.send(t, http.MethodPatch, "/api/me", map[string]any{
				"currentLocation":    map[string]any{"country": c.residence},
				"workAuthorizations": []map[string]any{{"country": "DE", "status": "eligible"}, {"country": "CA", "status": "need_visa"}},
			})
			f.shortlist(t)
			f.settled(t)
			var vals []any
			stored, _ := apiGet(t, f.base, fmt.Sprintf("/api/extension/fill/%d", f.vacancy))
			for _, raw := range stored["answers"].([]any) {
				if a := raw.(map[string]any); a["key"] == "sponsor" {
					vals = a["values"].([]any)
				}
			}
			if c.want == "No" && (len(vals) != 1 || vals[0] != "No") {
				t.Errorf("living in %s: answer = %v, want No", c.residence, vals)
			}
			if c.want == "" && len(vals) == 1 && vals[0] == "No" {
				t.Errorf("living in %s with no authorization there: answered No", c.residence)
			}
		})
	}
}

func TestPreparationOnPaidProviderIsRefusedBeforeAnyRequestWhileBulkWorkIsNotAllowed(t *testing.T) {
	var requests atomic.Int64
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(provider.Close)
	settings := filepath.Join(t.TempDir(), "sifty.yaml")
	cfg := fmt.Sprintf("providers:\n  paidbox: {type: openai, model: gpt-turbo, cost: paid, endpoint: %q}\nwork: {reading: paidbox, shortlist_check: paidbox, preparation: paidbox}\n", provider.URL)
	if err := os.WriteFile(settings, []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	f := newFormFixOn(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", func(d *db.DB, store *config.Store) modelSource {
		return models.NewGate(d, store, false, nil, nil)
	}, settings)
	f.site.answer(200, ashbyForm)
	f.shortlist(t)
	view := f.settled(t)

	if n := requests.Load(); n != 0 {
		t.Errorf("paid provider received %d requests, want 0", n)
	}
	if view["state"] != "failed" || view["text"] == "" {
		t.Errorf("view = %v, want a failed preparation that says why", view)
	}
}

func TestOpenQuestionLeftEmptyIsAskedAgainExactlyOnceUnlessItsNoteSaysWhatToAdd(t *testing.T) {
	for _, c := range []struct {
		note     string
		calls    int
		wantNote string
	}{{"", 2, ""}, {"Add: a project where you used Kafka", 1, "Add: a project where you used Kafka"}} {
		t.Run(c.note, func(t *testing.T) {
			f, m := draftingFix(t, "Platform")
			m.empty, m.note = true, c.note
			f.shortlist(t)
			f.settled(t)

			prompts := m.asked()
			if len(prompts) != c.calls {
				t.Fatalf("drafting calls = %d, want %d", len(prompts), c.calls)
			}
			if c.calls == 2 {
				if second := prompts[1][strings.Index(prompts[1], "\nQUESTIONS\n"):]; !strings.Contains(second, "Tell us about a hard project") || strings.Contains(second, "Team preference") {
					t.Errorf("the second call must ask only the question left empty: %q", second)
				}
			}
			story := f.field(t, "story")
			if vals, _ := story["values"].([]any); len(vals) != 0 {
				t.Errorf("story = %v, want no answer", story)
			}
			if story["note"] != orElse(c.wantNote, "Sifty has no answer for this yet") {
				t.Errorf("story note = %v, want %q", story["note"], orElse(c.wantNote, "Sifty has no answer for this yet"))
			}
		})
	}
}

func TestDraftingUsesTheEmployersLongerVacancyTextAsPlainText(t *testing.T) {
	m := &drafting{team: "Platform"}
	f := newFormFixWith(t, "https://job-boards.greenhouse.io/stackworks/jobs/4001", "https://boards-api.greenhouse.io/v1/boards/stackworks/jobs/4001?", m)
	content := "&lt;p&gt;employer-text-marker: you will run the Ledger &amp;amp; Payments platform.&lt;/p&gt;" +
		strings.Repeat("&lt;p&gt;You own reliability, capacity planning and the on-call rota for the whole payments estate.&lt;/p&gt;", 5)
	data, _ := json.Marshal(map[string]any{"content": content, "questions": []any{
		map[string]any{"label": "Tell us about a hard project", "required": true, "fields": []any{map[string]any{"name": "story", "type": "textarea", "values": []any{}}}},
	}})
	f.site.answer(200, string(data))
	f.shortlist(t)
	f.settled(t)

	prompts := m.asked()
	if len(prompts) != 1 {
		t.Fatalf("drafting calls = %d, want 1", len(prompts))
	}
	for _, want := range []string{"employer-text-marker", "Ledger & Payments platform", "on-call rota"} {
		if !strings.Contains(prompts[0], want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	for _, unwanted := range []string{"&lt;", "&amp;", "<p>", "cross-functional teams"} {
		if strings.Contains(prompts[0], unwanted) {
			t.Errorf("prompt holds %q", unwanted)
		}
	}
}

type namesFields struct{}

func (namesFields) Complete(_ context.Context, r models.Request) (models.Response, error) {
	if !strings.Contains(r.Prompt, "\nQUESTIONS\n") {
		return models.Response{Text: `{"answers":[]}`}, nil
	}
	return models.Response{Text: `{"answers":[
{"key":"workplace","values":[],"asks":[],"sources":[],"note":"","use":"current_company"},
{"key":"workcity","values":[],"asks":[],"sources":[],"note":"","use":"current_company"},
{"key":"relocate","values":[],"asks":[],"sources":[],"note":"","use":"city"},
{"key":"education","values":[],"asks":[],"sources":[],"note":"","use":"current_company"},
{"key":"employer","values":[],"asks":[],"sources":[],"note":"","use":"current_company"},
{"key":"motivation","values":[],"asks":[],"sources":[],"note":"","use":"current_company"}]}`}, nil
}

const placeForm = `{"data":{"jobPosting":{"applicationForm":{"sections":[{"fieldEntries":[
{"id":"e1","field":{"path":"workplace","title":"Anticipated Work Location (City, Country)","type":"Location"},"isRequired":true,"isHidden":null},
{"id":"e2","field":{"path":"workcity","title":"Preferred city of work","type":"String"},"isRequired":false,"isHidden":null},
{"id":"e3","field":{"path":"relocate","title":"Which city would you relocate to?","type":"String"},"isRequired":false,"isHidden":null},
{"id":"e4","field":{"path":"education","title":"Education history","type":"String"},"isRequired":false,"isHidden":null},
{"id":"e5","field":{"path":"employer","title":"Who is your current or previous employer?","type":"String"},"isRequired":false,"isHidden":null},
{"id":"e6","field":{"path":"motivation","title":"Why do you want to join our company?","type":"String"},"isRequired":false,"isHidden":null}
]}]}}}}`

func TestModelNamedMyDataFieldIsTakenOnlyWhenTheQuestionNamesIt(t *testing.T) {
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", namesFields{})
	f.site.answer(200, placeForm)
	f.send(t, http.MethodPatch, "/api/me", map[string]any{
		"experience":      []map[string]any{{"company": "Quillworks", "title": "Engineer", "start": "2020-01", "current": true}},
		"currentLocation": map[string]any{"city": "Lisbon", "country": "Portugal"},
	})
	f.shortlist(t)
	f.settled(t)

	for _, key := range []string{"workplace", "workcity", "education", "motivation"} {
		fl := f.field(t, key)
		if vals, _ := fl["values"].([]any); fl == nil || len(vals) != 0 || fl["note"] != "" && fl["note"] != nil {
			t.Errorf("%s = %v, want an open question with no answer", key, fl)
		}
	}
	if fl := f.field(t, "employer"); fl == nil || fmt.Sprint(fl["values"]) != "[Quillworks]" || fl["source"] != "my_data" {
		t.Errorf("employer = %v, want the company from My data", fl)
	}
	if fl := f.field(t, "relocate"); fl == nil || fmt.Sprint(fl["values"]) != "[Lisbon]" || fl["source"] != "my_data" {
		t.Errorf("relocate = %v, want the city from My data", fl)
	}
}
