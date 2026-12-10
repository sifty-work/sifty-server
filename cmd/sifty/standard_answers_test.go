package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/analysis"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type stdQ struct {
	key, label, typ string
	required        bool
	options         []string
}

func yn(key, label string) stdQ {
	return stdQ{key: key, label: label, typ: "ValueSelect", options: []string{"Yes", "No"}}
}

func choose(key, label string, multi bool, options ...string) stdQ {
	typ := map[bool]string{true: "MultiValueSelect", false: "ValueSelect"}[multi]
	return stdQ{key: key, label: label, typ: typ, options: options}
}

func short(key, label string) stdQ { return stdQ{key: key, label: label, typ: "String"} }
func open(key, label string) stdQ  { return stdQ{key: key, label: label, typ: "LongText"} }
func (q stdQ) needed() stdQ        { q.required = true; return q }
func (q stdQ) fillKind() string {
	return map[string]string{"String": "short_text", "LongText": "long_text", "ValueSelect": "choice", "MultiValueSelect": "multiple_choice"}[q.typ]
}
func auths(pairs ...string) []map[string]any {
	var out []map[string]any
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, map[string]any{"country": pairs[i], "status": pairs[i+1]})
	}
	return out
}

func ashbyJSON(form []stdQ) string {
	var entries []map[string]any
	for i, q := range form {
		field := map[string]any{"path": q.key, "title": q.label, "type": q.typ}
		if len(q.options) > 0 {
			var selectable []map[string]string
			for _, o := range q.options {
				selectable = append(selectable, map[string]string{"label": o, "value": o})
			}
			field["selectableValues"] = selectable
		}
		entries = append(entries, map[string]any{"id": fmt.Sprintf("e%d", i), "field": field, "isRequired": q.required, "isHidden": nil})
	}
	body, _ := json.Marshal(map[string]any{"data": map[string]any{"jobPosting": map[string]any{"applicationForm": map[string]any{"sections": []any{map[string]any{"fieldEntries": entries}}}}}})
	return string(body)
}

type askLog struct {
	mu      sync.Mutex
	calls   [][]string
	replies map[string]string
}

func (m *askLog) Complete(_ context.Context, r models.Request) (models.Response, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := strings.Index(r.Prompt, "\nQUESTIONS\n")
	if i < 0 {
		return models.Response{Text: `{"answers":[]}`}, nil
	}
	var asked []struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.Prompt[i+len("\nQUESTIONS\n"):])), &asked); err != nil {
		return models.Response{}, err
	}
	var keys, entries []string
	for _, q := range asked {
		keys = append(keys, q.Key)
		entry, ok := m.replies[q.Key]
		if !ok {
			entry = draft([]string{"Drafted text"}, "", []string{knownLabel}, "")
		}
		entries = append(entries, fmt.Sprintf(`{"key":%q,"skip":false,%s}`, q.Key, entry))
	}
	m.calls = append(m.calls, keys)
	return models.Response{Text: `{"answers":[` + strings.Join(entries, ",") + `]}`}, nil
}

func draft(values []string, note string, sources []string, use string) string {
	v, _ := json.Marshal(values)
	s, _ := json.Marshal(sources)
	return fmt.Sprintf(`"values":%s,"asks":[],"sources":%s,"note":%q,"use":%q`, v, orNull(s), note, use)
}

func orNull(b []byte) []byte {
	if string(b) == "null" {
		return []byte("[]")
	}
	return b
}

func (m *askLog) asked() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var all []string
	for _, c := range m.calls {
		all = append(all, c...)
	}
	return all
}

func (m *askLog) reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = nil
}

type stdFix struct {
	formFix
	model  *askLog
	form   []stdQ
	edited map[string]bool
}

func newStdFix(t *testing.T, form ...stdQ) stdFix {
	t.Helper()
	m := &askLog{replies: map[string]string{}}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.site.answer(200, ashbyJSON(form))
	f.knows(t, knownFact)
	return stdFix{f, m, form, map[string]bool{}}
}

func (f stdFix) at(t *testing.T, location string) {
	t.Helper()
	if _, err := f.d.Exec(`UPDATE vacancy SET location=? WHERE id=?`, location, f.vacancy); err != nil {
		t.Fatal(err)
	}
	if err := analysis.Analyse(context.Background(), f.d, loadForAnalysis(f.d), f.vacancy, 1); err != nil {
		t.Fatal(err)
	}
}

func (f stdFix) patch(t *testing.T, path string, payload map[string]any) {
	t.Helper()
	f.send(t, http.MethodPatch, path, payload)
}

func (f stdFix) decide(t *testing.T, vacancy int64, from, to string) {
	t.Helper()
	f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", vacancy), map[string]any{"profile": 1, "from": from, "to": to})
}

func (f stdFix) apply(t *testing.T, vacancy int64) {
	t.Helper()
	f.decide(t, vacancy, "inbox", "shortlist")
	f.decide(t, vacancy, "shortlist", "applied")
}

func (f stdFix) prepare(t *testing.T) {
	t.Helper()
	f.shortlist(t)
	f.settled(t)
}

func (f stdFix) stored(t *testing.T, key string) formread.Field {
	t.Helper()
	form, _, err := formread.Load(context.Background(), f.d, harnessID, f.vacancy)
	if err != nil {
		t.Fatal(err)
	}
	for _, fl := range form.Fields {
		if fl.ID == key {
			return fl
		}
	}
	t.Fatalf("the store holds no field %s", key)
	return formread.Field{}
}

func (f stdFix) fill(t *testing.T) map[string]any {
	t.Helper()
	fields := make([]map[string]any, len(f.form))
	for i, q := range f.form {
		fields[i] = fillField(q.key, q.label, q.fillKind(), q.options...)
		fields[i]["required"] = q.required
	}
	return fillAt(t, f.base, ashbyPage, fields...)
}

func filledValues(reply map[string]any, key string) (string, bool) {
	for _, raw := range reply["answers"].([]any) {
		if a := raw.(map[string]any); a["key"] == key {
			var values []string
			for _, v := range a["values"].([]any) {
				values = append(values, v.(string))
			}
			return strings.Join(values, ", "), true
		}
	}
	return "", false
}

func (f stdFix) assertAnswer(t *testing.T, reply map[string]any, key, want string) {
	t.Helper()
	if got := strings.Join(f.stored(t, key).Values, ", "); got != want {
		t.Errorf("%s: stored answer = %q, want %q", key, got, want)
	}
	if got, ok := filledValues(reply, key); !ok || got != want {
		t.Errorf("%s: filled answer = %q (answered %v), want %q", key, got, ok, want)
	}
	if slices.Contains(f.model.asked(), key) {
		t.Errorf("%s: answered by code but sent to the model", key)
	}
	source := map[bool]string{true: "user", false: "my_data"}[f.edited[key]]
	if got := f.stored(t, key).Source; got != source {
		t.Errorf("%s: stored source %q, want %q", key, got, source)
	}
	if row := f.field(t, key); row == nil || row["source"] != source {
		t.Errorf("%s: Application row %v, want a row with source %q", key, row, source)
	}
}

func (f stdFix) assertLeft(t *testing.T, reply map[string]any, key, note string) {
	t.Helper()
	if got := f.stored(t, key); len(got.Values) != 0 || got.Note != note {
		t.Errorf("%s: stored values %v note %q, want no value and %q", key, got.Values, got.Note, note)
	}
	if slices.Contains(f.model.asked(), key) {
		t.Errorf("%s: left to the user but sent to the model", key)
	}
	if shown := f.field(t, key); shown == nil || len(shown["values"].([]any)) != 0 || shown["note"] != note || shown["source"] != "" || shown["confirm"] != false {
		t.Errorf("%s: shown on the Application page as %v, want a row with no value and the note %q", key, shown, note)
	}
	if got, ok := leftKeys(reply)[key]; !ok || got != note {
		t.Errorf("%s: fill left it with %q (listed %v), want %q", key, got, ok, note)
	}
	if got, ok := filledValues(reply, key); ok {
		t.Errorf("%s: fill answered %q, want it left", key, got)
	}
}

func (f stdFix) assertModelHad(t *testing.T, key string) formread.Field {
	t.Helper()
	if !slices.Contains(f.model.asked(), key) {
		t.Errorf("%s: not sent to the model, asked %v", key, f.model.asked())
	}
	return f.stored(t, key)
}

const (
	draftedByTheModel = "<drafted by the model>"
	askedToAdd        = "<no value, an Add note>"
)

func (f stdFix) expect(t *testing.T, p phase) {
	t.Helper()
	for key, want := range p.answers {
		switch want {
		case draftedByTheModel:
			if got := f.assertModelHad(t, key); got.Source != "drafted" || strings.Join(got.Values, ",") != "Drafted text" {
				t.Errorf("%s: stored %v from %q, want the model's draft and no Yes or No from code", key, got.Values, got.Source)
			}
		case askedToAdd:
			if got := f.assertModelHad(t, key); len(got.Values) != 0 || !strings.HasPrefix(got.Note, "Add:") {
				t.Errorf("%s: stored %v with note %q, want no value and an Add note", key, got.Values, got.Note)
			}
		}
	}
	reply := f.fill(t)
	for key, want := range p.answers {
		if want != draftedByTheModel && want != askedToAdd {
			f.assertAnswer(t, reply, key, want)
		}
	}
	for key, note := range p.left {
		f.assertLeft(t, reply, key, note)
	}
}

type phase struct {
	change  func(*testing.T, stdFix)
	answers map[string]string
	left    map[string]string
}

type stdCase struct {
	name     string
	form     []stdQ
	location string
	phases   []phase
}

func (c stdCase) run(t *testing.T) {
	t.Helper()
	f := newStdFix(t, c.form...)
	f.at(t, c.location)
	for i, p := range c.phases {
		if p.change != nil {
			p.change(t, f)
		}
		f.model.reset()
		if i == 0 {
			f.prepare(t)
		} else {
			f.retry(t)
		}
		f.expect(t, p)
	}
}

func runCases(t *testing.T, cases []stdCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, c.run)
	}
}

func edit(key string, values ...string) func(*testing.T, stdFix) {
	return func(t *testing.T, f stdFix) {
		row := f.field(t, key)
		if row == nil {
			t.Fatalf("%s is not on the Application page", key)
		}
		f.edited[key] = true
		f.patch(t, fmt.Sprintf("/api/vacancies/%d/application/fields/%s", f.vacancy, key), map[string]any{"values": append([]string{}, values...), "revision": row["revision"]})
	}
}

func adds(keys ...string) func(*testing.T, stdFix) {
	return func(t *testing.T, f stdFix) {
		for _, key := range keys {
			f.model.replies[key] = draft([]string{"No"}, "Add: the fact that answers it", nil, "")
		}
	}
}

func me(payload map[string]any) func(*testing.T, stdFix) {
	return func(t *testing.T, f stdFix) { f.patch(t, "/api/me", payload) }
}

func profile(payload map[string]any) func(*testing.T, stdFix) {
	return func(t *testing.T, f stdFix) { f.patch(t, "/api/profiles/1", payload) }
}

func together(steps ...func(*testing.T, stdFix)) func(*testing.T, stdFix) {
	return func(t *testing.T, f stdFix) {
		for _, step := range steps {
			step(t, f)
		}
	}
}

const (
	noteSome     = "Left to you: you can work in some of this job's countries, not all"
	noteNoPlace  = "Left to you: this job names no country"
	noteNoOption = "Left to you: none of the options is this job's country"
	noteNoMyData = "Not in My data"
	noteNoHolder = "Left to you: no profile holds this job"
	noteMixed    = "Left to you: unclear whether this asks about work authorization or sponsorship"
)

func TestWorkAuthorizationAndSponsorshipFollowTheJobsCountries(t *testing.T) {
	both := []stdQ{yn("spons", "Will you now or in the future require sponsorship?"), yn("auth", "Are you legally authorized to work in the country of this role?")}
	eu := me(map[string]any{"workAuthorizations": auths("EU", "eligible")})
	mixed := []stdQ{
		yn("either", "Are you authorized to work in the United States, or will you require sponsorship?").needed(),
		yn("start", "Can you start without visa sponsorship?").needed()}
	residence := yn("home", "Are you authorized to work in the country where you currently reside?")
	runCases(t, []stdCase{
		{"a European authorization does not cover a New York role", both, "New York, NY, United States", []phase{{eu, map[string]string{"spons": "Yes", "auth": "No"}, nil}}},
		{"a European authorization covers a Berlin role", both, "Berlin, Germany", []phase{{eu, map[string]string{"spons": "No", "auth": "Yes"}, nil}}},
		{"an authorization for only some of the countries leaves the question", both[1:], "London, United Kingdom; Paris, France", []phase{{
			me(map[string]any{"workAuthorizations": auths("GB", "eligible", "FR", "need_visa")}), nil, map[string]string{"auth": noteSome}}}},
		{"a worldwide remote role names no country", both[:1], "Remote - Worldwide", []phase{{eu, nil, map[string]string{"spons": noteNoPlace}}}},
		{"no stated authorization leaves every authorization question", append([]stdQ{yn("uk", "Are you authorized to work in the United Kingdom?"), residence}, both[1]), "Berlin, Germany", []phase{{
			me(map[string]any{"currentLocation": map[string]any{"city": "Amsterdam", "country": "Netherlands"}}), nil, map[string]string{"auth": noteNoMyData, "uk": noteNoMyData, "home": noteNoMyData}}}},
		{"the country the question names wins over the vacancy's", []stdQ{yn("uk", "Are you authorized to work in the United Kingdom?")}, "Berlin, Germany", []phase{{
			me(map[string]any{"workAuthorizations": auths("GB", "eligible")}), map[string]string{"uk": "Yes"}, nil}}},
		{"a residence question needs the current location", []stdQ{residence}, "Berlin, Germany", []phase{
			{together(eu, me(map[string]any{"currentLocation": map[string]any{"city": "Amsterdam", "country": "Netherlands"}})), map[string]string{"home": "Yes"}, nil},
			{me(map[string]any{"currentLocation": nil}), nil, map[string]string{"home": noteNoMyData}},
		}},
		{"a sponsorship question worded as a real form words it", []stdQ{yn("real", "Will you require Acme to sponsor you for a work permit now or in the future?")}, "New York, NY, United States", []phase{{eu, map[string]string{"real": "Yes"}, nil}}},
		{"authorized without needing sponsorship is an authorization question for a covered user", []stdQ{
			yn("without", "Are you legally authorized to work in the United States without the need for visa sponsorship?"),
			yn("requiring", "Are you legally authorized to work in the United States without requiring visa sponsorship?")}, "New York, NY, United States", []phase{{
			me(map[string]any{"workAuthorizations": auths("US", "eligible")}), map[string]string{"without": "Yes", "requiring": "Yes"}, nil}}},
		{"authorized without needing sponsorship is an authorization question for an uncovered user", []stdQ{
			yn("without", "Are you legally authorized to work in the United States without the need for visa sponsorship?"),
			yn("requiring", "Are you legally authorized to work in the United States without requiring visa sponsorship?"),
			yn("germany", "Are you eligible to work in Germany without requiring sponsorship?")}, "New York, NY, United States", []phase{{
			eu, map[string]string{"without": "No", "requiring": "No", "germany": "Yes"}, nil}}},
		{"sponsorship words before authorization words are a sponsorship question for an uncovered user", []stdQ{yn("both", "Will you need sponsorship to obtain or maintain work authorization?")}, "New York, NY, United States", []phase{{
			eu, map[string]string{"both": "Yes"}, nil}}},
		{"sponsorship words before authorization words are a sponsorship question for a covered user", []stdQ{yn("both", "Will you need sponsorship to obtain or maintain work authorization?")}, "New York, NY, United States", []phase{{
			me(map[string]any{"workAuthorizations": auths("US", "eligible")}), map[string]string{"both": "No"}, nil}}},
		{"any other mixed label is left whatever My data states", mixed, "New York, NY, United States", []phase{
			{me(map[string]any{"workAuthorizations": auths("US", "eligible")}), nil, map[string]string{"either": noteMixed, "start": noteMixed}},
			{me(map[string]any{"workAuthorizations": auths("EU", "eligible")}), nil, map[string]string{"either": noteMixed, "start": noteMixed}},
			{me(map[string]any{"workAuthorizations": []map[string]any{}}), nil, map[string]string{"either": noteMixed, "start": noteMixed}},
		}},
		{"a question whether a work permit is needed is a sponsorship question", []stdQ{
			yn("require", "Do you require a work permit to work in Germany?"), yn("need", "Do you need a work permit to work in Germany?"),
			yn("visa", "Do you require a visa or work permit to work in Germany?")}, "Berlin, Germany", []phase{
			{eu, map[string]string{"require": "No", "need": "No", "visa": "No"}, nil},
			{me(map[string]any{"workAuthorizations": auths("US", "eligible")}), map[string]string{"require": "Yes", "need": "Yes", "visa": "Yes"}, nil},
		}},
		{"holding a valid work permit is an authorization question", []stdQ{yn("valid", "Do you have a valid work permit?")}, "Berlin, Germany", []phase{{eu, map[string]string{"valid": "Yes"}, nil}}},
		{"a named country outside the authorizations is No and never goes to the model", []stdQ{yn("ca", "Are you authorized to work in Canada?")}, "Berlin, Germany", []phase{{eu, map[string]string{"ca": "No"}, nil}}},
	})
}

func TestCountriesTheUserExpectsToWorkInAnswerTheirFollowOnQuestions(t *testing.T) {
	form := []stdQ{
		choose("where", "Countries you anticipate working in", true, "United Kingdom", "France"),
		yn("auth", "Are you authorized to work in those locations?"),
		yn("spons", "Will you require sponsorship for those locations?"),
	}
	uk := me(map[string]any{"workAuthorizations": auths("GB", "eligible")})
	withOther := []stdQ{
		choose("where", "Countries you anticipate working in", true, "United Kingdom", "France", "EMEA"),
		yn("auth", "Are you authorized to work in those locations?"),
		yn("spons", "Will you require sponsorship for those locations?"),
	}
	bothLeft := func(note string) map[string]string { return map[string]string{"auth": note, "spons": note} }
	allLeft := func(note string) map[string]string {
		return map[string]string{"where": note, "auth": note, "spons": note}
	}
	runCases(t, []stdCase{
		{"a London role is answered with the United Kingdom", form, "London, United Kingdom", []phase{{uk, map[string]string{"where": "United Kingdom", "auth": "Yes", "spons": "No"}, nil}}},
		{"a visa-bound country among the chosen ones flips the follow-on answers", form, "London, United Kingdom; Paris, France", []phase{{
			me(map[string]any{"workAuthorizations": auths("GB", "eligible", "FR", "need_visa")}), map[string]string{"where": "United Kingdom, France", "auth": "No", "spons": "Yes"}, nil}}},
		{"a vacancy with no known country leaves all three", form, "Narnia", []phase{{uk, nil, allLeft(noteNoPlace)}}},
		{"a chosen value that names no country leaves both follow-ons", withOther, "London, United Kingdom", []phase{
			{uk, map[string]string{"where": "United Kingdom", "auth": "Yes", "spons": "No"}, nil},
			{edit("where", "EMEA"), map[string]string{"where": "EMEA"}, bothLeft("Left to you: a chosen location is not a country")},
			{edit("where", "United Kingdom", "EMEA"), nil, bothLeft("Left to you: a chosen location is not a country")},
		}},
		{"the location(s) a form says were selected follow a changed countries answer", []stdQ{
			choose("where", "Countries you anticipate working in", true, "United States", "Canada", "EMEA"),
			yn("auth", "Are you authorized to work in the location(s) you selected in your previous response?"),
			yn("spons", "Will you require Acme to sponsor you for a work permit now or in the future for the location(s) you selected in your previous response?")}, "New York, NY, United States", []phase{
			{me(map[string]any{"workAuthorizations": auths("EU", "eligible")}), map[string]string{"where": "United States", "auth": "No", "spons": "Yes"}, nil},
			{edit("where", "EMEA"), map[string]string{"where": "EMEA"}, bothLeft("Left to you: a chosen location is not a country")},
		}},
		{"a cleared countries answer leaves both follow-ons", form, "London, United Kingdom", []phase{
			{uk, map[string]string{"where": "United Kingdom", "auth": "Yes", "spons": "No"}, nil},
			{edit("where"), nil, bothLeft("Left to you: no location is chosen")},
		}},
		{"no option naming the job's country leaves all three", form, "Lisbon, Portugal", []phase{{
			me(map[string]any{"workAuthorizations": auths("EU", "eligible")}), nil, allLeft(noteNoOption)}}},
	})
}

func TestRelocationAndRemoteComeFromTheProfilesHoldingTheVacancy(t *testing.T) {
	reloc := yn("reloc", "Open to relocation?")
	remote := yn("remote", "Do you plan to work remotely?")
	relocation := func(v string, places ...string) func(*testing.T, stdFix) {
		return profile(map[string]any{"relocation": v, "relocationPlaces": places})
	}
	modes := func(list, mode string) func(*testing.T, stdFix) {
		return profile(map[string]any{"workMode": map[string]any{list: []string{mode}}})
	}
	second := func(t *testing.T, f stdFix) {
		out := f.send(t, http.MethodPost, "/api/profiles", map[string]any{"name": "Second"})
		f.patch(t, fmt.Sprintf("/api/profiles/%.0f", out["id"]), map[string]any{"targetRoles": []string{"Backend Engineer"}, "relocation": "no"})
	}
	notSet := "Left to you: relocation is not set in your profile"
	runCases(t, []stdCase{
		{"the sole profile's relocation answers Yes, No or nothing", []stdQ{reloc}, "Berlin, Germany", []phase{
			{relocation("yes"), map[string]string{"reloc": "Yes"}, nil},
			{relocation("no"), map[string]string{"reloc": "No"}, nil},
			{relocation(""), nil, map[string]string{"reloc": notSet}},
		}},
		{"chosen places must include the vacancy's country", []stdQ{reloc}, "Berlin, Germany", []phase{
			{relocation("places", "EU"), map[string]string{"reloc": "Yes"}, nil},
			{relocation("places", "CA"), nil, map[string]string{"reloc": "Left to you: your relocation places do not include this job's country"}},
		}},
		{"profiles that differ leave the question", []stdQ{reloc}, "Berlin, Germany", []phase{{
			together(relocation("yes"), second), nil, map[string]string{"reloc": "Left to you: your profiles differ on this"}}}},
		{"options richer than a plain yes and no stay with the user", []stdQ{choose("reloc", "Open to relocation?", false, "Yes, anywhere", "Within the EU only", "No")}, "Berlin, Germany", []phase{{
			relocation("yes"), nil, map[string]string{"reloc": "Left to you: the options are not a yes or no"}}}},
		{"remote follows the preference list Remote is in", []stdQ{remote}, "Berlin, Germany", []phase{
			{modes("preferred", "remote"), map[string]string{"remote": "Yes"}, nil},
			{profile(map[string]any{"workMode": map[string]any{"never": []string{"remote"}}}), map[string]string{"remote": "No"}, nil},
			{profile(map[string]any{"workMode": map[string]any{"unwanted": []string{"remote"}}}), map[string]string{"remote": "No"}, nil},
			{profile(map[string]any{"workMode": map[string]any{}}), nil, map[string]string{"remote": "Left to you: no remote preference in your profile"}},
		}},
		{"short texts that are not yes or no questions are not answered by the profile", []stdQ{
			short("cities", "Which cities are you willing to relocate to?"), short("days", "How many days a week can you work from home?")}, "Berlin, Germany", []phase{{
			together(relocation("yes"), modes("preferred", "remote")), map[string]string{"cities": draftedByTheModel, "days": draftedByTheModel}, nil}}},
		{"hybrid never answers a remote question", []stdQ{remote, yn("hybrid", "Are you open to hybrid work?")}, "Berlin, Germany", []phase{{
			modes("preferred", "hybrid"), map[string]string{"hybrid": "Yes"}, map[string]string{"remote": "Left to you: no remote preference in your profile"}}}},
		{"remote never answers a hybrid question", []stdQ{remote, yn("hybrid", "Are you open to hybrid work?")}, "Berlin, Germany", []phase{{
			modes("preferred", "remote"), map[string]string{"remote": "Yes"}, map[string]string{"hybrid": "Left to you: no hybrid preference in your profile"}}}},
	})
}

func TestFormerEmployerComesFromTheExperience(t *testing.T) {
	acme := yn("acme", "Have you ever been employed by Acme?")
	roles := func(companies ...string) func(*testing.T, stdFix) {
		var experience []map[string]any
		for _, c := range companies {
			experience = append(experience, map[string]any{"company": c, "title": "Engineer", "start": "2020-01"})
		}
		return me(map[string]any{"experience": experience})
	}
	runCases(t, []stdCase{
		{"a role at the named company after normalisation answers Yes", []stdQ{acme}, "Berlin, Germany", []phase{{roles("Acme Corp"), map[string]string{"acme": "Yes"}, nil}}},
		{"roles elsewhere answer No", []stdQ{acme}, "Berlin, Germany", []phase{{roles("Initech"), map[string]string{"acme": "No"}, nil}}},
		{"an empty experience is not No", []stdQ{acme}, "Berlin, Germany", []phase{{nil, nil, map[string]string{"acme": noteNoMyData}}}},
		{"short texts that are not yes or no questions get no Yes or No", []stdQ{
			short("what", "What companies have you worked for?"), short("which", "Which companies have you worked for?"),
			short("list", "List the employers you have worked for:"), short("years", "How many years have you worked at Google?")}, "Berlin, Germany", []phase{{
			roles("Acme Corp"), map[string]string{"what": draftedByTheModel, "which": draftedByTheModel, "list": draftedByTheModel, "years": draftedByTheModel}, nil}}},
		{"a question about someone else or several companies is not the user's own", []stdQ{
			yn("ref", "Were you referred by a current or former employee?").needed(),
			yn("referred", "Were you referred by a former employee of Acme?").needed(),
			yn("knows", "Do you know anyone who previously worked at Acme?").needed(),
			yn("several", "Have you worked for Google, Meta or Amazon?").needed()}, "Berlin, Germany", []phase{{
			together(roles("Acme Corp"), adds("ref", "referred", "knows", "several")), map[string]string{"ref": askedToAdd, "referred": askedToAdd, "knows": askedToAdd, "several": askedToAdd}, nil}}},
		{"relatives, someone known and a present job are not the user's own past work", []stdQ{
			yn("relatives", "Do you have relatives employed by Acme?").needed(),
			yn("anyone", "Do you know anyone employed by Acme?").needed(),
			yn("known", "Is anyone you know employed by Acme?").needed(),
			yn("now", "Are you currently employed by Acme?").needed(),
			yn("been", "Have you been employed by Acme?")}, "Berlin, Germany", []phase{{
			together(roles("Acme Corp"), adds("relatives", "anyone", "known", "now")), map[string]string{"relatives": askedToAdd, "anyone": askedToAdd, "known": askedToAdd, "now": askedToAdd, "been": "Yes"}, nil}}},
		{"the user's own forms are still recognised", []stdQ{
			yn("either", "Are you a current or former employee of Acme?"), yn("former", "Former employee of Acme?"), yn("been", "Have you previously been employed by Acme?")}, "Berlin, Germany", []phase{{
			roles("Acme Corp"), map[string]string{"either": "Yes", "former": "Yes", "been": "Yes"}, nil}}},
		{"the label's company counts, and us is the vacancy's", []stdQ{yn("us", "Have you worked for us before?"), yn("other", "Have you ever been employed by Initech?")}, "Berlin, Germany", []phase{{
			roles("Stackworks Inc."), map[string]string{"us": "Yes", "other": "No"}, nil}}},
	})
}

func TestAppliedBeforeIsYesOnlyForAnotherAppliedVacancyOfThisAccount(t *testing.T) {
	applied := yn("applied", "Have you previously applied to Stackworks?")
	none := "Left to you: no earlier application to this company in Sifty"
	another := func(t *testing.T, f stdFix) int64 {
		return insertFullVacancy(t, f.d, "https://boards.example.test/stackworks/jobs/9001", "Senior Backend Engineer", "Stackworks")
	}
	runCases(t, []stdCase{
		{"another applied vacancy of the company is an earlier application", []stdQ{applied}, "Berlin, Germany", []phase{{
			func(t *testing.T, f stdFix) { f.apply(t, another(t, f)) }, map[string]string{"applied": "Yes"}, nil}}},
		{"this vacancy's own Applied state is not", []stdQ{applied}, "Berlin, Germany", []phase{
			{nil, nil, map[string]string{"applied": none}},
			{func(t *testing.T, f stdFix) { f.decide(t, f.vacancy, "shortlist", "applied") }, nil, map[string]string{"applied": none}},
		}},
		{"a question about applying for something else is not this question", []stdQ{
			yn("visa", "Have you previously applied for a US work visa?").needed(), short("when", "If you previously applied, when?")}, "Berlin, Germany", []phase{{
			func(t *testing.T, f stdFix) {
				f.model.replies["visa"] = draft([]string{"No"}, "Add: whether you applied for a US work visa", nil, "")
				f.apply(t, another(t, f))
			}, map[string]string{"visa": askedToAdd, "when": draftedByTheModel}, nil}}},
		{"a family member's application is not this question", []stdQ{yn("family", "Has a family member previously applied to us?").needed()}, "Berlin, Germany", []phase{{
			together(adds("family"), func(t *testing.T, f stdFix) { f.apply(t, another(t, f)) }), map[string]string{"family": askedToAdd}, nil}}},
		{"us and a named other company are recognised", []stdQ{yn("us", "Have you applied to us before?"), yn("initech", "Have you previously applied to Initech?")}, "Berlin, Germany", []phase{{
			func(t *testing.T, f stdFix) {
				f.apply(t, another(t, f))
				f.apply(t, insertFullVacancy(t, f.d, "https://boards.example.test/initech/jobs/9002", "Senior Backend Engineer", "Initech"))
			}, map[string]string{"us": "Yes", "initech": "Yes"}, nil}}},
		{"shortlisting another vacancy is not", []stdQ{applied}, "Berlin, Germany", []phase{{
			func(t *testing.T, f stdFix) { f.decide(t, another(t, f), "inbox", "shortlist") }, nil, map[string]string{"applied": none}}}},
		{"another account's applications are not this account's", []stdQ{applied}, "Berlin, Germany", []phase{{
			func(t *testing.T, f stdFix) {
				morgan, err := auth.New(f.d, time.Now).Add(context.Background(), "morgan", "an invented password")
				if err != nil {
					t.Fatal(err)
				}
				res, err := f.d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Default"}')`, morgan)
				if err != nil {
					t.Fatal(err)
				}
				pid, _ := res.LastInsertId()
				if _, err := f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (?, ?, 'applied', '', 'then')`, pid, another(t, f)); err != nil {
					t.Fatal(err)
				}
			}, nil, map[string]string{"applied": none}}}},
	})
}

func TestARequiredChoiceWithoutAFactIsNotGuessed(t *testing.T) {
	const label = "Do you hold an active security clearance?"
	evidence := func(t *testing.T, f stdFix) {
		doc := f.send(t, http.MethodPost, "/api/documents", map[string]any{"name": "cv.txt", "text": "Payment systems engineer who built ledgers."})
		f.patch(t, fmt.Sprintf("/api/documents/%.0f", doc["id"]), map[string]any{"evidence": true})
	}
	for _, c := range []struct {
		name     string
		required bool
		reply    string
		value    string
		note     string
	}{
		{"a required answer with an Add note is cleared even with a surviving source", true, draft([]string{"No"}, "Add: whether you hold an active security clearance", []string{"Resume · Payment systems engineer"}, ""), "", "Add: whether you hold an active security clearance"},
		{"a required answer that names no source is cleared", true, draft([]string{"No"}, "Your data holds no clearance.", nil, ""), "", "Add: the fact this answer needs"},
		{"an optional answer is kept as drafted", false, draft([]string{"No"}, "Your data holds no clearance.", nil, ""), "No", "Your data holds no clearance."},
	} {
		t.Run(c.name, func(t *testing.T) {
			q := yn("clearance", label)
			q.required = c.required
			f := newStdFix(t, q)
			f.model.replies["clearance"] = c.reply
			evidence(t, f)
			f.prepare(t)

			if !slices.Contains(f.model.asked(), "clearance") {
				t.Fatalf("the question was not sent to the model: %v", f.model.asked())
			}
			shown := f.field(t, "clearance")
			if shown == nil {
				t.Fatal("the open question is not on the Application page")
			}
			stored := f.stored(t, "clearance")
			var shownValues []string
			for _, v := range shown["values"].([]any) {
				shownValues = append(shownValues, v.(string))
			}
			if got, view := strings.Join(stored.Values, ","), strings.Join(shownValues, ","); got != c.value || view != c.value {
				t.Errorf("stored %q, shown %q, want %q", got, view, c.value)
			}
			if stored.Note != c.note || shown["note"] != c.note {
				t.Errorf("note stored %q shown %v, want %q", stored.Note, shown["note"], c.note)
			}
		})
	}
}

func TestQuestionsLeftToTheUserNeverReachTheModel(t *testing.T) {
	f := newStdFix(t,
		yn("auth", "Are you legally authorized to work in the country of this role?"),
		choose("where", "Countries you anticipate working in", true, "United Kingdom", "France"),
		yn("reloc", "Open to relocation?"),
		yn("remote", "Do you plan to work remotely?"),
		yn("former", "Have you ever been employed by Acme?"),
		yn("applied", "Have you previously applied to Stackworks?"),
		open("why", "Why would you like to work at Stackworks?"),
		choose("eeo_gender", "Gender", false, "Man", "Woman", "Prefer not to say"),
	)
	f.at(t, "Berlin, Germany")
	f.prepare(t)

	if got := f.model.asked(); !slices.Equal(got, []string{"why"}) {
		t.Errorf("the model was asked %v, want only the open question", got)
	}
	reply := f.fill(t)
	for key, note := range map[string]string{
		"auth": noteNoMyData, "where": noteNoOption, "reloc": "Left to you: relocation is not set in your profile",
		"remote": "Left to you: no remote preference in your profile", "former": noteNoMyData,
		"applied": "Left to you: no earlier application to this company in Sifty",
	} {
		f.assertLeft(t, reply, key, note)
	}
	var gender map[string]any
	for _, raw := range reply["answers"].([]any) {
		if a := raw.(map[string]any); a["key"] == "eeo_gender" {
			gender = a
		}
	}
	if gender == nil || gender["extensionKey"] != "gender" || gender["value"] != nil || gender["values"] != nil {
		t.Errorf("gender answer = %v, want an extension key and no value", gender)
	}
	if got := f.stored(t, "eeo_gender"); len(got.Values) != 0 {
		t.Errorf("the store holds %v for gender", got.Values)
	}
}

func TestAPlaceConditionAppliesOnlyWhenTheUserIsLocatedThere(t *testing.T) {
	city := short("city", "If located in the US, in what city?")
	in := func(city, country string) func(*testing.T, stdFix) {
		return me(map[string]any{"currentLocation": map[string]any{"city": city, "country": country}})
	}
	t.Run("another country", stdCase{"", []stdQ{city}, "Berlin, Germany", []phase{{in("Amsterdam", "Netherlands"), nil,
		map[string]string{"city": "Does not apply: you are located in Netherlands. Type N/A if the form requires an answer."}}}}.run)
	t.Run("no current location", stdCase{"", []stdQ{city}, "Berlin, Germany", []phase{{nil, nil, map[string]string{"city": noteNoMyData}}}}.run)
	t.Run("the same country", func(t *testing.T) {
		f := newStdFix(t, city)
		f.model.replies["city"] = draft(nil, "", nil, "city")
		in("Boston", "United States")(t, f)
		f.prepare(t)
		stored := f.stored(t, "city")
		if strings.Join(stored.Values, ",") != "Boston" || stored.Source != "my_data" || strings.HasPrefix(stored.Note, "Does not apply:") {
			t.Errorf("city = %v from %q with note %q, want Boston from My data", stored.Values, stored.Source, stored.Note)
		}
	})
}

func TestAnExtensionPageMatchedToNoVacancyLeavesProfileAndUsQuestionsToTheUser(t *testing.T) {
	d := openTestDB(t)
	base := newRouteServer(t, d, runner.New(d, nil, time.Now, nil))
	insertFullVacancy(t, d, "https://boards.example.test/stackworks/jobs/4001", "Backend Engineer", "Stackworks")
	earlier := insertFullVacancy(t, d, "https://boards.example.test/acme/jobs/1", "Backend Engineer", "Acme")
	if _, err := d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) SELECT id, ?, 'applied', '', 'then' FROM profile WHERE account=?`, earlier, harnessID); err != nil {
		t.Fatal(err)
	}
	if _, status := apiSend(t, http.MethodPatch, base, "/api/me", map[string]any{"experience": []map[string]any{{"company": "Acme", "title": "Engineer", "start": "2020-01"}}}); status != http.StatusOK {
		t.Fatal("my data refused")
	}
	reply := fillAt(t, base, "https://boards.example.test/stackworks/jobs/4999",
		fillField("reloc", "Open to relocation?", "yes_no"),
		fillField("remote", "Do you plan to work remotely?", "yes_no"),
		fillField("us", "Have you worked for us before?", "yes_no"),
		fillField("acme", "Have you ever been employed by Acme?", "yes_no"),
		fillField("applied", "Have you previously applied to Acme?", "yes_no"),
	)
	if reply["vacancy"] != nil {
		t.Fatalf("the page matched %v", reply["vacancy"])
	}
	left := leftKeys(reply)
	for _, key := range []string{"reloc", "remote", "us", "applied"} {
		if left[key] != noteNoHolder {
			t.Errorf("%s: left with %q, want %q", key, left[key], noteNoHolder)
		}
		if got, ok := filledValues(reply, key); ok {
			t.Errorf("%s: answered %q", key, got)
		}
	}
	if got, _ := filledValues(reply, "acme"); got != "Yes" {
		t.Errorf("a named company on an unmatched page = %q, want Yes", got)
	}
}

func TestStandardAnswersAreYourDataRowsFilledByTheExtensionAndLeftOnesBlockSubmit(t *testing.T) {
	t.Run("an edited relocation answer is kept by the next preparation", func(t *testing.T) {
		f := newStdFix(t, yn("reloc", "Open to relocation?"))
		f.patch(t, "/api/profiles/1", map[string]any{"relocation": "yes"})
		f.prepare(t)
		row := f.field(t, "reloc")
		if row == nil {
			t.Fatal("the answered relocation row is not on the Application page")
		}
		f.patch(t, fmt.Sprintf("/api/vacancies/%d/application/fields/reloc", f.vacancy), map[string]any{"values": []string{"No"}, "revision": row["revision"]})
		f.retry(t)
		if got := f.stored(t, "reloc"); strings.Join(got.Values, ",") != "No" || got.Source != "user" {
			t.Errorf("relocation after a new preparation = %v from %q, want the user's No", got.Values, got.Source)
		}
	})
	t.Run("a saved question and answer wins over the profile", func(t *testing.T) {
		f := newStdFix(t, yn("remote", "Do you plan to work remotely?"))
		f.patch(t, "/api/profiles/1", map[string]any{"workMode": map[string]any{"preferred": []string{"remote"}}})
		f.send(t, http.MethodPost, "/api/qa", map[string]any{"question": "Do you plan to work remotely?", "answer": "No"})
		f.prepare(t)
		if got := f.stored(t, "remote"); strings.Join(got.Values, ",") != "No" || got.Source != "qa" {
			t.Errorf("remote = %v from %q, want the saved No", got.Values, got.Source)
		}
		if row := f.field(t, "remote"); row == nil || row["source"] != "qa" || fmt.Sprint(row["values"]) != "[No]" {
			t.Errorf("Application row = %v, want the saved No listed from qa", row)
		}
	})
}
