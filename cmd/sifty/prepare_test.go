package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type formSite struct {
	mu     sync.Mutex
	prefix string
	body   string
	status int
	page   string
	paged  int
	hold   chan struct{}
	asked  chan struct{}
	err    error
}

func (s *formSite) holdData() (release func(), asked <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hold, s.asked = make(chan struct{}), make(chan struct{}, 1)
	return func() { close(s.hold) }, s.asked
}

func (s *formSite) answer(status int, body string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.body = status, body
}

func (s *formSite) Get(ctx context.Context, url string, _ fetch.Opt) (fetch.Response, error) {
	s.mu.Lock()
	hold, asked := s.hold, s.asked
	s.mu.Unlock()
	if hold != nil && strings.HasPrefix(url, s.prefix) {
		select {
		case asked <- struct{}{}:
		default:
		}
		select {
		case <-hold:
		case <-ctx.Done():
			return fetch.Response{}, ctx.Err()
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return fetch.Response{}, s.err
	}
	if url == s.page && s.paged == 403 {
		return fetch.Response{}, fetch.ErrBlocked
	}
	if url == s.page && s.paged == 200 {
		return fetch.Response{URL: url, Status: 200, Body: []byte("<html></html>")}, nil
	}
	if !strings.HasPrefix(url, s.prefix) || s.status == 404 {
		return fetch.Response{}, fetch.ErrNotFound
	}
	if s.status == 403 {
		return fetch.Response{}, fetch.ErrBlocked
	}
	return fetch.Response{URL: url, Status: s.status, Body: []byte(s.body)}, nil
}

type formFix struct {
	d       *db.DB
	r       *runner.Runner
	base    string
	site    *formSite
	vacancy int64
}

type noDrafts struct{}

func (noDrafts) Complete(context.Context, models.Request) (models.Response, error) {
	return models.Response{Text: `{"answers":[]}`}, nil
}

func newFormFix(t *testing.T, pageURL, dataPrefix string) formFix {
	t.Helper()
	return newFormFixWith(t, pageURL, dataPrefix, noDrafts{})
}

func newFormFixWith(t *testing.T, pageURL, dataPrefix string, m models.Model) formFix {
	t.Helper()
	return newFormFixOn(t, pageURL, dataPrefix, func(*db.DB, *config.Store) modelSource { return fixedModel{m} }, filepath.Join(t.TempDir(), "sifty.yaml"))
}

func newFormFixOn(t *testing.T, pageURL, dataPrefix string, source func(*db.DB, *config.Store) modelSource, settings string) formFix {
	t.Helper()
	d := openTestDB(t)
	r := runner.New(d, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	site := &formSite{prefix: dataPrefix, status: 200}
	src := registerKindsOn(t, r, d, source, settings, catalog.New(d, time.Now), time.Now, site)
	base := newRouteServerOn(t, d, r, candidate.Readers{PDF: candidate.ProgramText{Program: filepath.Join(t.TempDir(), "absent")}}, nil, src)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Start(ctx)
	insertProfile(t, d, 1, "Backend Engineer")
	return formFix{d: d, r: r, base: base, site: site, vacancy: insertFullVacancy(t, d, pageURL, "Backend Engineer", "Stackworks")}
}

func (f formFix) shortlist(t *testing.T) {
	t.Helper()
	out, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/decision", f.vacancy), map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
	if status != http.StatusOK {
		t.Fatalf("shortlist: status %d: %v", status, out)
	}
}

func (f formFix) application(t *testing.T) map[string]any {
	t.Helper()
	out, status := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d/application", f.vacancy))
	if status != http.StatusOK {
		t.Fatalf("GET application: status %d: %v", status, out)
	}
	return out
}

func (f formFix) settled(t *testing.T) map[string]any {
	t.Helper()
	var view map[string]any
	waitFor(t, 5*time.Second, func() bool {
		view = f.application(t)
		return view["state"] != "reading" && view["state"] != "checking" && view["state"] != "unread"
	})
	return view
}

func fieldLines(view map[string]any) []string {
	var out []string
	fields, _ := view["fields"].([]any)
	for _, raw := range fields {
		f := raw.(map[string]any)
		var options []string
		for _, o := range f["options"].([]any) {
			options = append(options, o.(string))
		}
		out = append(out, fmt.Sprintf("%s|%s|%s|%v|%s", f["key"], f["label"], f["kind"], f["required"], strings.Join(options, ",")))
	}
	return out
}

const ashbyPage = "https://jobs.ashbyhq.com/stackworks/0b1c2d3e-4f50-4a6b-8c7d-9e0f1a2b3c4d"

const ashbyForm = `{"data":{"jobPosting":{"applicationForm":{"sections":[{"fieldEntries":[
{"id":"e1","field":{"path":"_systemfield_name","title":"Name","type":"String"},"isRequired":true,"isHidden":null},
{"id":"e2","field":{"path":"team","title":"Team preference","type":"ValueSelect","selectableValues":[{"label":"Platform","value":"Platform"},{"label":"Product","value":"Product"}]},"isRequired":false,"isHidden":null},
{"id":"e3","field":{"path":"story","title":"Tell us about a hard project","type":"LongText"},"isRequired":true,"isHidden":null},
{"id":"e4","field":{"path":"referrer","title":"Referral code","type":"String"},"isRequired":false,"isHidden":true},
{"id":"e5","field":{"path":"eeo_gender","title":"Gender","type":"ValueSelect","selectableValues":[{"label":"Man","value":"Man"},{"label":"Woman","value":"Woman"},{"label":"Non-binary","value":"Non-binary"},{"label":"Prefer not to say","value":"Prefer not to say"}]},"isRequired":false,"isHidden":null},
{"id":"e6","field":{"path":"eeo_race","title":"Race / ethnicity","type":"ValueSelect","selectableValues":[{"label":"Asian","value":"Asian"},{"label":"White","value":"White"},{"label":"Prefer not to say","value":"Prefer not to say"}]},"isRequired":false,"isHidden":null},
{"id":"e7","field":{"path":"eeo_veteran","title":"Veteran status","type":"ValueSelect","selectableValues":[{"label":"Veteran","value":"Veteran"},{"label":"Not a veteran","value":"Not a veteran"},{"label":"Prefer not to say","value":"Prefer not to say"}]},"isRequired":false,"isHidden":null},
{"id":"e8","field":{"path":"eeo_disability","title":"Disability status","type":"ValueSelect","selectableValues":[{"label":"Yes, I have a disability","value":"Yes, I have a disability"},{"label":"No, I do not","value":"No, I do not"},{"label":"Prefer not to say","value":"Prefer not to say"}]},"isRequired":false,"isHidden":null}
]}]}}}}`

func TestShortlistedAshbyVacancyGetsItsFormReadWithRequiredMarksAndOptions(t *testing.T) {
	f := newFormFix(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql")
	f.site.answer(200, ashbyForm)
	f.shortlist(t)

	view := f.settled(t)
	if view["state"] != "ready" {
		t.Fatalf("state = %v, view %v", view["state"], view)
	}
	want := []string{
		"team|Team preference|choice|false|Platform,Product",
		"story|Tell us about a hard project|long_text|true|",
	}
	if got := fieldLines(view); !reflect.DeepEqual(got, want) {
		t.Errorf("fields = %q\nwant     %q", got, want)
	}
	merged := f
	merged.vacancy += 1000
	f.d.Exec(`INSERT INTO vacancy_alias (old_id, new_id) VALUES (?, ?)`, merged.vacancy, f.vacancy)
	if got := fieldLines(merged.application(t)); !reflect.DeepEqual(got, want) {
		t.Errorf("fields under the id the vacancy had before a merge = %q\nwant     %q", got, want)
	}

	fillReply := fillAt(t, f.base, ashbyPage,
		fillField("eeo_gender", "Gender", "choice", "Man", "Woman", "Non-binary", "Prefer not to say"),
		fillField("eeo_veteran", "Veteran status", "choice", "Veteran", "Not a veteran", "Prefer not to say"),
	)
	for _, raw := range fillReply["answers"].([]any) {
		a := raw.(map[string]any)
		if ek, ok := a["extensionKey"].(string); !ok || ek == "" {
			t.Errorf("fill answer %v: missing extensionKey, want gender or veteran", a["key"])
		}
	}
}

const leverPage = "https://jobs.lever.co/stackworks/5a6b7c8d-9e0f-4a1b-8c2d-3e4f5a6b7c8d"

const leverForm = `<!DOCTYPE html><html><body><form method="POST" action="/stackworks/5a6b7c8d-9e0f-4a1b-8c2d-3e4f5a6b7c8d/apply">
<input type="hidden" name="accountId" value="acc-1">
<input type="file" name="resume">
<input type="hidden" name="resumeStorageId" value="">
<input type="text" name="name" required>
<input type="email" name="email" required>
<input type="text" name="phone" required>
<input type="text" name="location" required>
<input type="hidden" name="selectedLocation" value="">
<input type="text" name="org">
<input type="text" name="urls[LinkedIn]">
<input type="text" name="urls[GitHub]">
<input type="text" name="urls[Personal site]">
<input type="hidden" name="cards[c1][baseTemplate]" value="{&quot;id&quot;:&quot;c1&quot;,&quot;text&quot;:&quot;Work eligibility&quot;,&quot;fields&quot;:[{&quot;type&quot;:&quot;dropdown&quot;,&quot;required&quot;:true,&quot;text&quot;:&quot;Are you allowed to work in the EU?&quot;,&quot;options&quot;:[{&quot;text&quot;:&quot;Yes&quot;},{&quot;text&quot;:&quot;No&quot;}]},{&quot;type&quot;:&quot;multiple-choice&quot;,&quot;required&quot;:false,&quot;text&quot;:&quot;When could you start?&quot;,&quot;options&quot;:[{&quot;text&quot;:&quot;Now&quot;},{&quot;text&quot;:&quot;In a month&quot;}]}]}">
<select name="cards[c1][field0]"><option value="">Select</option><option>Yes</option><option>No</option></select>
<input type="radio" name="cards[c1][field1]" value="Now"><input type="radio" name="cards[c1][field1]" value="In a month">
<input type="hidden" name="cards[c2][baseTemplate]" value="{&quot;id&quot;:&quot;c2&quot;,&quot;text&quot;:&quot;More about you&quot;,&quot;fields&quot;:[{&quot;type&quot;:&quot;multiple-select&quot;,&quot;required&quot;:false,&quot;text&quot;:&quot;Which tools have you used?&quot;,&quot;options&quot;:[{&quot;text&quot;:&quot;Go&quot;},{&quot;text&quot;:&quot;Postgres&quot;}]},{&quot;type&quot;:&quot;textarea&quot;,&quot;required&quot;:true,&quot;text&quot;:&quot;Tell us about a project you are proud of&quot;,&quot;options&quot;:[]}]}">
<input type="checkbox" name="cards[c2][field0]" value="Go"><input type="checkbox" name="cards[c2][field0]" value="Postgres">
<textarea name="cards[c2][field1]"></textarea>
<select name="eeo[gender]"><option value="">Select ...</option><option>Female</option><option>Male</option><option>Decline to self-identify</option></select>
<select name="eeo[race]"><option value="">Select ...</option><option>Asian</option><option>White</option></select>
<select name="eeo[veteran]"><option value="">Select ...</option><option>I am a veteran</option><option>I am not a veteran</option></select>
<select name="eeo[disability]"><option value="">Select ...</option><option>Yes, I have a disability</option><option>No, I do not have a disability</option></select>
<input type="hidden" name="linkedInData" value="">
<input type="hidden" name="origin" value="https://jobs.lever.co/stackworks/5a6b7c8d-9e0f-4a1b-8c2d-3e4f5a6b7c8d">
<input type="hidden" name="referer" value="">
<input type="hidden" name="timezone" value="Europe/Berlin">
<input type="hidden" name="socialReferralKey" value="">
<input type="hidden" name="socialSource" value="">
<input type="hidden" name="source" value="">
<textarea name="h-captcha-response" style="display:none"></textarea>
<button type="submit">Submit application</button>
</form></body></html>`

func TestShortlistedLeverVacancyGetsItsFormReadFromTheApplyPage(t *testing.T) {
	m := &drafting{}
	f := newFormFixWith(t, leverPage, leverPage+"/apply", m)
	f.site.answer(200, leverForm)
	f.shortlist(t)

	view := f.settled(t)
	if view["state"] != "ready" {
		t.Fatalf("state = %v, view %v", view["state"], view)
	}
	stored, _, err := formread.Load(context.Background(), f.d, harnessID, f.vacancy)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, fl := range stored.Fields {
		got = append(got, fmt.Sprintf("%s|%s|%s|%v|%s", fl.ID, fl.Label, fl.Kind, fl.Required, strings.Join(fl.Options, ",")))
	}
	want := []string{
		"resume|Resume/CV|file|false|",
		"name|Full name|short_text|true|",
		"email|Email|email|true|",
		"phone|Phone|short_text|true|",
		"location|Current location|short_text|true|",
		"org|Current company|short_text|false|",
		"urls[LinkedIn]|LinkedIn|short_text|false|",
		"urls[GitHub]|GitHub|short_text|false|",
		"urls[Personal site]|Personal site|short_text|false|",
		"Are you allowed to work in the EU?|Are you allowed to work in the EU?|choice|true|Yes,No",
		"When could you start?|When could you start?|choice|false|Now,In a month",
		"Which tools have you used?|Which tools have you used?|multiple_choice|false|Go,Postgres",
		"Tell us about a project you are proud of|Tell us about a project you are proud of|long_text|true|",
		"eeo[gender]|Gender|choice|false|Female,Male,Decline to self-identify",
		"eeo[race]|Race|choice|false|Asian,White",
		"eeo[veteran]|Veteran status|choice|false|I am a veteran,I am not a veteran",
		"eeo[disability]|Disability status|choice|false|Yes, I have a disability,No, I do not have a disability",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("fields = %q\nwant     %q", got, want)
	}
	open := want[9:13]
	if lines := fieldLines(view); !reflect.DeepEqual(lines, open) {
		t.Errorf("open questions = %q\nwant           %q", lines, open)
	}
	if len(m.asked()) == 0 {
		t.Fatal("the model was not asked to draft the open questions")
	}
	for _, prompt := range m.asked() {
		_, asked, _ := strings.Cut(prompt, "\nQUESTIONS\n")
		for _, leaked := range []string{"Gender", "Race", "Veteran", "Disability", "Full name", "accountId", "h-captcha-response"} {
			if strings.Contains(asked, leaked) {
				t.Errorf("the model was asked about %q: %s", leaked, asked)
			}
		}
	}
}

func TestClosedPostingIsShownAsClosedNotAsUnreadable(t *testing.T) {
	cases := []struct {
		name, page, data, answer string
		status, pageStatus       int
		state, text, action      string
	}{
		{"an Ashby posting that is null", ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", `{"data":{"jobPosting":null}}`, 200, 0, "closed", "This posting is closed", "Apply directly"},
		{"an Ashby error answer without data", ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", `{"errors":[{"message":"x"}]}`, 200, 0, "unreadable", "The Ashby form could not be read", "Paste the form"},
		{"an Ashby error answer with null data", ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", `{"data":null,"errors":[{"message":"x"}]}`, 200, 0, "unreadable", "The Ashby form could not be read", "Paste the form"},
		{"a Lever apply page the site no longer has", leverPage, leverPage + "/apply", "", 404, 0, "closed", "This posting is closed", "Apply directly"},
		{"an Ashby form address the site no longer has while the posting page is open", ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", "", 404, 200, "unreadable", "The Ashby form could not be read", "Paste the form"},
		{"an Ashby form address the site no longer has while the posting page is blocked", ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", "", 404, 403, "unreadable", "The Ashby form could not be read", "Paste the form"},
		{"a Lever apply page the site blocks", leverPage, leverPage + "/apply", "", 403, 0, "unreadable", "The Lever form could not be read", "Paste the form"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFormFix(t, tc.page, tc.data)
			f.site.answer(tc.status, tc.answer)
			f.site.page, f.site.paged = tc.page, tc.pageStatus
			f.shortlist(t)

			view := f.settled(t)
			if view["state"] != tc.state || view["text"] != tc.text || view["action"] != tc.action {
				t.Errorf("view = %v", view)
			}
		})
	}
}

func TestKnownSystemWithoutQuestionListIsUnreadableNotAnEmptyForm(t *testing.T) {
	f := newFormFix(t, "https://job-boards.greenhouse.io/stackworks/jobs/4001", "https://boards-api.greenhouse.io/v1/boards/stackworks/jobs/4001?")
	f.site.answer(200, `{"id":4001,"title":"Backend Engineer"}`)
	f.shortlist(t)

	view := f.settled(t)
	if view["state"] != "unreadable" || view["text"] != "The Greenhouse form could not be read" || view["action"] != "Paste the form" {
		t.Errorf("view = %v", view)
	}
	if got := fieldLines(view); len(got) != 0 {
		t.Errorf("fields = %q, want none", got)
	}
}

const greenhouseFirst = `{"questions":[
{"label":"Why Stackworks?","required":false,"fields":[{"name":"question_1","type":"textarea","values":[]}]},
{"label":"Notice period","required":true,"fields":[{"name":"question_2","type":"input_text","values":[]}]}
]}`

const greenhouseSecond = `{"questions":[
{"label":"Which team fits you best?","required":true,"fields":[{"name":"question_2","type":"multi_value_single_select","values":[{"label":"Below 50k","value":1},{"label":"Above 50k","value":2}]}]},
{"label":"Why Stackworks?","required":false,"fields":[{"name":"question_9","type":"textarea","values":[]}]}
]}`

const greenhouseTracked = `{"questions":[
{"label":"Why Stackworks?","required":false,"fields":[{"name":"question_64000001","type":"textarea","values":[]}]},
{"label":"Which payment systems have you built?","required":true,"fields":[{"name":"question_64000002","type":"input_text","values":[]}]},
{"label":"Fingerprint","required":false,"fields":[{"name":"question_64000003","type":"input_text","values":[]}]},
{"label":"  FINGERPRINT ","required":false,"fields":[{"name":"question_64000004","type":"input_text","values":[]}]},
{"label":"Do you use fingerprint sign-in at work?","required":true,"fields":[{"name":"question_64000005","type":"input_text","values":[]}]}
]}`

func TestAGreenhouseTrackingFieldIsLeftOutAndAQuestionNamingItIsKept(t *testing.T) {
	m := &drafting{}
	f := newFormFixWith(t, "https://job-boards.greenhouse.io/stackworks/jobs/4001", "https://boards-api.greenhouse.io/v1/boards/stackworks/jobs/4001?", m)
	f.site.answer(200, greenhouseTracked)
	f.send(t, http.MethodPatch, "/api/me", map[string]any{"email": "rowan@example.test"})
	doc := f.send(t, http.MethodPost, "/api/documents", map[string]any{"name": "cv.txt", "text": "Rowan Quill\nPayment systems engineer with unique-evidence-marker."})
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/documents/%.0f", doc["id"]), map[string]any{"evidence": true})
	f.shortlist(t)

	view := f.settled(t)

	want := []string{
		"question_64000001|Why Stackworks?|long_text|false|",
		"question_64000002|Which payment systems have you built?|short_text|true|",
		"question_64000005|Do you use fingerprint sign-in at work?|short_text|true|",
	}
	if got := fieldLines(view); strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("listed fields = %q, want the two questions and the one naming the word %q", got, want)
	}
	prompts := m.asked()
	if len(prompts) == 0 {
		t.Fatal("no drafting call was made")
	}
	if !strings.Contains(prompts[0], "Which payment systems have you built?") || !strings.Contains(prompts[0], "Do you use fingerprint sign-in at work?") {
		t.Errorf("prompt lacks a question the form holds: %s", prompts[0])
	}
	for _, p := range prompts {
		for _, id := range []string{"question_64000003", "question_64000004"} {
			if strings.Contains(p, id) {
				t.Errorf("a prompt holds the left-out field %s", id)
			}
		}
	}
}

func TestReadingAgainKeepsAFieldByItsUniqueLabelAndDropsOneThatVanished(t *testing.T) {
	f := newFormFix(t, "https://job-boards.greenhouse.io/stackworks/jobs/4001", "https://boards-api.greenhouse.io/v1/boards/stackworks/jobs/4001?")
	f.site.answer(200, greenhouseFirst)
	f.shortlist(t)
	f.settled(t)

	f.site.answer(200, greenhouseSecond)
	out, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/application/retry", f.vacancy), nil)
	if status != http.StatusOK {
		t.Fatalf("retry: status %d: %v", status, out)
	}
	view := f.settled(t)
	want := []string{
		"question_2|Which team fits you best?|choice|true|Below 50k,Above 50k",
		"question_1|Why Stackworks?|long_text|false|",
	}
	if got := fieldLines(view); !reflect.DeepEqual(got, want) {
		t.Errorf("fields = %q\nwant     %q", got, want)
	}
}

func TestFormTemplateTakingItsHostFromThePageAddressIsRefusedAndBuiltInOnesUsed(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "vocab"), 0700); err != nil {
		t.Fatal(err)
	}
	forms := "forms:\n  - hosts: [careers.example.test]\n    system: Example\n    page: '^/(?P<sub>[a-z]+)/(?P<id>[0-9]+)'\n    data: https://{sub}.example.test/api/{id}\n    questions:\n      - list: questions\n        label: label\n"
	if err := os.WriteFile(filepath.Join(dir, "vocab", "forms.yaml"), []byte(forms), 0600); err != nil {
		t.Fatal(err)
	}
	got := recoveredAtStart(t, dir)
	want := "Your form templates file vocab/forms.yaml could not be used and was moved to " + brokenFileIn(t, filepath.Join(dir, "vocab"), "forms.yaml") + ". " +
		"The host careers.example.test takes the host of its data address from the page's address; a template fixes the host. The built-in form templates are used."
	if len(got) != 1 || got[0].File != "forms.yaml" || got[0].Text != want {
		t.Errorf("recovered = %+v, want text %q", got, want)
	}
}
