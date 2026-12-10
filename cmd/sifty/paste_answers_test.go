package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

const (
	salaryQuestion = "What are your salary expectations and why does this role fit you?"
	goQuestion     = "How many years of Go have you used?"
	remoteQuestion = "Describe your experience with remote work and time zones"
	arrangement    = "Which work arrangement suits you?"
	startMonth     = "Preferred start month"
	joinQuestion   = "Why do you want to join us?"
	noteNoAnswer   = "Sifty has no answer for this yet"

	relocationQuestion = "Are you open to relocation?"
)

type blockedDrafting struct {
	mu     sync.Mutex
	hold   chan struct{}
	asked  []string
	drafts map[string]string
	fail   error
}

func newBlockedDrafting(drafts map[string]string) *blockedDrafting {
	return &blockedDrafting{hold: make(chan struct{}), drafts: drafts}
}

func (m *blockedDrafting) release() { close(m.hold) }

func (m *blockedDrafting) rearm() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hold, m.fail = make(chan struct{}), nil
}

func (m *blockedDrafting) failWith(err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fail = err
}

func (m *blockedDrafting) labelsAsked() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.asked)
}

func (m *blockedDrafting) Complete(ctx context.Context, r models.Request) (models.Response, error) {
	i := strings.Index(r.Prompt, "\nQUESTIONS\n")
	if i < 0 {
		return models.Response{Text: `{"answers":[]}`}, nil
	}
	var questions []struct {
		Key     string   `json:"key"`
		Label   string   `json:"label"`
		Options []string `json:"options"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(r.Prompt[i+len("\nQUESTIONS\n"):])), &questions); err != nil {
		return models.Response{}, err
	}
	m.mu.Lock()
	hold := m.hold
	for _, q := range questions {
		m.asked = append(m.asked, q.Label)
	}
	m.mu.Unlock()
	select {
	case <-hold:
	case <-ctx.Done():
		return models.Response{}, ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail != nil {
		return models.Response{}, m.fail
	}
	var entries []string
	for _, q := range questions {
		text, ok := m.drafts[q.Label]
		if !ok && len(q.Options) > 0 {
			text = q.Options[0]
		} else if !ok {
			text = "A drafted answer for: " + q.Label
		}
		entries = append(entries, fmt.Sprintf(`{"key":%q,"skip":false,%s}`, q.Key, draft([]string{text}, "", []string{knownLabel}, "")))
	}
	return models.Response{Text: `{"answers":[` + strings.Join(entries, ",") + `]}`}, nil
}

func pastedQuestion(label string, options ...string) map[string]any {
	return map[string]any{"label": label, "required": false, "options": append([]string{}, options...)}
}

func (f formFix) useQuestions(t *testing.T, questions ...map[string]any) map[string]any {
	t.Helper()
	return f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/application/questions", f.vacancy), questions)
}

func (f formFix) prepared(t *testing.T) map[string]any {
	t.Helper()
	var view map[string]any
	waitFor(t, 5*time.Second, func() bool {
		view = f.application(t)
		return view["state"] != "answering" && view["state"] != "reading"
	})
	return view
}

func (f formFix) keyOf(t *testing.T, label string) string {
	t.Helper()
	fields, _ := f.application(t)["fields"].([]any)
	for _, raw := range fields {
		if fl := raw.(map[string]any); fl["label"] == label {
			return fl["key"].(string)
		}
	}
	t.Fatalf("no field labelled %q", label)
	return ""
}

func (f formFix) edit(t *testing.T, label string, values ...string) {
	t.Helper()
	key := f.keyOf(t, label)
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/vacancies/%d/application/fields/%s", f.vacancy, key), map[string]any{"values": values, "revision": f.field(t, key)["revision"]})
}

func (f formFix) fieldNamed(t *testing.T, label string) map[string]any {
	t.Helper()
	return f.field(t, f.keyOf(t, label))
}

func valuesArray(t *testing.T, row map[string]any) []any {
	t.Helper()
	values, ok := row["values"].([]any)
	if !ok {
		t.Errorf("%q has values %v, want a JSON array", row["label"], row["values"])
	}
	return values
}

func countOf(fields []any, label string) int {
	n := 0
	for _, raw := range fields {
		if raw.(map[string]any)["label"] == label {
			n++
		}
	}
	return n
}

func TestPastedQuestionsAreRowsChoicesOrCards(t *testing.T) {
	t.Run("kinds are set while preparation runs and drafts arrive when it ends", func(t *testing.T) {
		m := newBlockedDrafting(map[string]string{goQuestion: "5"})
		m.release()
		f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
		f.knows(t, knownFact)
		f.hold.Store(true)
		f.send(t, http.MethodPatch, "/api/me", map[string]any{"currentLocation": map[string]any{"city": "Amsterdam", "country": "Netherlands"}})
		f.send(t, http.MethodPatch, "/api/profiles/1", map[string]any{"relocation": "yes"})

		view := f.useQuestions(t, pastedQuestion("City"), pastedQuestion("Phone number"), pastedQuestion("LinkedIn Profile"),
			pastedQuestion(salaryQuestion), pastedQuestion(goQuestion), pastedQuestion(remoteQuestion),
			pastedQuestion(arrangement, "On site", "Hybrid", "Remote"), pastedQuestion(relocationQuestion, "Yes", "No"))
		if got := waitingReason(t, f.base, "answer_stored"); got != "paused" {
			t.Fatalf("preparation job while held: reason %q, want paused", got)
		}
		if view["state"] != "answering" || view["text"] != "Preparing answers…" {
			t.Errorf("view after Use these questions = %v %q, want answering with \"Preparing answers…\"", view["state"], view["text"])
		}
		held := f.application(t)
		if held["state"] != "answering" || held["text"] != "Preparing answers…" {
			t.Errorf("view while drafting is held = %v %q, want answering with \"Preparing answers…\"", held["state"], held["text"])
		}
		for _, label := range []string{salaryQuestion, goQuestion, remoteQuestion} {
			card := f.fieldNamed(t, label)
			if vals, _ := card["values"].([]any); card["kind"] != "long_text" || card["long"] != true || len(vals) != 0 || card["note"] != "" {
				t.Errorf("%q while drafting = kind %v long %v values %v note %q, want an empty card with no note", label, card["kind"], card["long"], vals, card["note"])
			}
		}

		if city := f.fieldNamed(t, "City"); city["source"] != "my_data" || fmt.Sprint(city["values"]) != "[Amsterdam]" {
			t.Errorf("City while drafting is held = %v, want a row with My data's value", city)
		}
		if phone := f.fieldNamed(t, "Phone number"); len(valuesArray(t, phone)) != 0 || phone["note"] != noteNoMyData || phone["source"] != "" || phone["confirm"] != false {
			t.Errorf("Phone number while drafting is held = %v, want a row with no value and the note %q", phone, noteNoMyData)
		}

		if reloc := f.fieldNamed(t, relocationQuestion); reloc["source"] != "my_data" || fmt.Sprint(reloc["values"]) != "[Yes]" {
			t.Errorf("%q while drafting is held = %v, want a row answered from the profile holding the vacancy", relocationQuestion, reloc)
		}
		for _, raw := range held["fields"].([]any) {
			fl := raw.(map[string]any)
			if want := slices.Contains([]any{"City", relocationQuestion}, fl["label"]); fl["confirm"] != false || (len(valuesArray(t, fl)) > 0) != want {
				t.Errorf("%q while drafting is held = values %v confirm %v, want a value only on the code-answered rows and no confirmation", fl["label"], fl["values"], fl["confirm"])
			}
		}
		stored, _, err := formread.Load(context.Background(), f.d, harnessID, f.vacancy)
		if err != nil {
			t.Fatal(err)
		}
		for _, fl := range stored.Fields {
			if fl.Label == "City" || fl.Label == "Phone number" {
				if len(fl.Values) != 0 || fl.Note != "" || fl.Source != "" {
					t.Errorf("%q stored after a read while held = %v %q %q, want nothing written by a view", fl.Label, fl.Values, fl.Note, fl.Source)
				}
			}
		}

		f.hold.Store(false)
		f.prepared(t)
		for label, draft := range map[string]string{salaryQuestion: "A drafted answer for: " + salaryQuestion, goQuestion: "5", remoteQuestion: "A drafted answer for: " + remoteQuestion} {
			card := f.fieldNamed(t, label)
			if card["kind"] != "long_text" || card["source"] != "drafted" || fmt.Sprint(card["values"]) != "["+draft+"]" {
				t.Errorf("%q after preparation = kind %v source %v values %v, want a long-text card drafted as %q", label, card["kind"], card["source"], card["values"], draft)
			}
		}
		if city := f.fieldNamed(t, "City"); city["kind"] != "short_text" || city["source"] != "my_data" || fmt.Sprint(city["values"]) != "[Amsterdam]" {
			t.Errorf("City = %v, want a row answered from My data", city)
		}
		if phone := f.fieldNamed(t, "Phone number"); len(valuesArray(t, phone)) != 0 || phone["note"] != noteNoMyData || phone["source"] != "" {
			t.Errorf("Phone number after preparation = %v, want the row held shows, unchanged", phone)
		}
		choice := f.fieldNamed(t, arrangement)
		if choice["kind"] != "choice" || fmt.Sprint(choice["options"]) != "[On site Hybrid Remote]" || fmt.Sprint(choice["values"]) != "[On site]" {
			t.Errorf("a question with options = %v, want a choice offering them", choice)
		}
		for _, label := range []string{"Phone number", "LinkedIn Profile"} {
			if row := f.fieldNamed(t, label); row["kind"] != "short_text" || row["long"] != false {
				t.Errorf("%q = kind %v long %v, want a row", label, row["kind"], row["long"])
			}
		}
		if asked := m.labelsAsked(); slices.ContainsFunc(asked, func(label string) bool {
			return slices.Contains([]string{"City", "Phone number", "LinkedIn Profile"}, label)
		}) {
			t.Errorf("the model was asked %q, want known fields answered by code alone", asked)
		}
	})

	t.Run("pasting again takes the new kind and keeps the answer", func(t *testing.T) {
		m := newBlockedDrafting(nil)
		m.release()
		f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
		ctx := context.Background()
		earlier := []string{salaryQuestion, goQuestion, remoteQuestion}
		var fields []formread.Field
		for _, label := range earlier {
			fields = append(fields, formread.NewField(label, false, nil))
		}
		if err := formread.Save(ctx, f.d, harnessID, f.vacancy, formread.Form{URL: ashbyPage, System: formread.SystemPage, Fields: fields}, formread.StateRead, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		var answers []formread.Field
		for _, fl := range fields {
			answers = append(answers, formread.Field{ID: fl.ID, Values: []string{"Kept: " + fl.Label}, Source: formread.SourceDrafted})
		}
		if err := formread.SaveAnswers(ctx, f.d, harnessID, f.vacancy, answers); err != nil {
			t.Fatal(err)
		}
		for _, fl := range fields {
			f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/application/fields/%s/ready", f.vacancy, fl.ID), map[string]any{"ready": true, "revision": f.field(t, fl.ID)["revision"]})
		}

		f.useQuestions(t, pastedQuestion(salaryQuestion), pastedQuestion(goQuestion), pastedQuestion(remoteQuestion), pastedQuestion(startMonth), pastedQuestion(joinQuestion))
		view := f.prepared(t)
		for _, fl := range fields {
			card := f.field(t, fl.ID)
			if card == nil || card["kind"] != "long_text" || card["ready"] != false || card["changed"] != true || fmt.Sprint(card["values"]) != "[Kept: "+fl.Label+"]" {
				t.Errorf("%q pasted again = %v, want the same key as a card keeping its answer, marked changed and not ready", fl.Label, card)
			}
		}
		if n := len(view["fields"].([]any)); n != 5 {
			t.Errorf("fields after pasting again = %d, want the 3 kept and the 2 new ones, with no copy", n)
		}

		f.edit(t, startMonth, "June")
		f.edit(t, joinQuestion, "Because the work matters.")
		f.useQuestions(t, pastedQuestion(startMonth, "January", "February", "March"), pastedQuestion(joinQuestion))
		view = f.prepared(t)
		month := f.fieldNamed(t, startMonth)
		if month["kind"] != "choice" || fmt.Sprint(month["options"]) != "[January February March]" || fmt.Sprint(month["values"]) != "[June]" || month["source"] != "user" || month["changed"] != true || month["ready"] != false {
			t.Errorf("%q pasted again with options = %v, want a choice keeping the user's \"June\", marked changed", startMonth, month)
		}
		reply := fillAt(t, f.base, ashbyPage, fillField(month["key"].(string), startMonth, "choice", "January", "February", "March"))
		if value, source := answerOf(t, reply, month["key"].(string)); value != "June" || source != "user" {
			t.Errorf("fill answered %q from %q for the kept answer, want \"June\" from user and no pick among the new options", value, source)
		}
		join := f.fieldNamed(t, joinQuestion)
		if join["kind"] != "long_text" || fmt.Sprint(join["values"]) != "[Because the work matters.]" || join["changed"] != nil {
			t.Errorf("%q pasted again unchanged = %v, want its edited answer with no changed mark", joinQuestion, join)
		}
		fieldsNow := view["fields"].([]any)
		if countOf(fieldsNow, startMonth) != 1 || countOf(fieldsNow, joinQuestion) != 1 {
			t.Errorf("fields after the second paste = %v, want neither question twice", fieldsNow)
		}
	})
}

func TestFieldsLeftToTheUserAreRowsWithNoAnswer(t *testing.T) {
	assertRow := func(t *testing.T, row map[string]any, label, note string) {
		t.Helper()
		if row == nil {
			t.Errorf("%q is not listed on the Application page, want a row with no answer", label)
			return
		}
		if vals, _ := row["values"].([]any); len(vals) != 0 || row["note"] != note || row["source"] != "" || row["confirm"] != false {
			t.Errorf("%q = values %v note %q source %q confirm %v, want no value, note %q, no source and no confirmation", label, vals, row["note"], row["source"], row["confirm"], note)
		}
	}

	t.Run("a pasted known field with nothing in My data", func(t *testing.T) {
		m := newBlockedDrafting(nil)
		m.release()
		f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
		f.useQuestions(t, pastedQuestion("Phone number"))
		f.prepared(t)
		row := f.fieldNamed(t, "Phone number")
		assertRow(t, row, "Phone number", noteNoMyData)
		reply := fillAt(t, f.base, ashbyPage, fillField(row["key"].(string), "Phone number", "short_text"))
		if got := leftKeys(reply)[row["key"].(string)]; got != noteNoMyData {
			t.Errorf("fill left Phone number with %q, want %q", got, noteNoMyData)
		}
		if len(reply["answers"].([]any)) != 0 {
			t.Errorf("fill answers = %v, want none", reply["answers"])
		}
		f.send(t, http.MethodPatch, "/api/me", map[string]any{"phone": "+000 000 0000"})
		if row := f.fieldNamed(t, "Phone number"); row["source"] != "my_data" || fmt.Sprint(row["values"]) != "[+000 000 0000]" || row["note"] != "" || row["confirm"] != false {
			t.Errorf("Phone number after a phone is added to My data = %v, want a row with the value from My data", row)
		}
	})

	t.Run("fields of a form read from an applicant tracking system", func(t *testing.T) {
		f := newStdFix(t,
			short("phone", "Phone number"),
			yn("auth", "Are you legally authorized to work in the country of this role?"),
			yn("reloc", "Open to relocation?"),
			short("city", "If located in the US, in what city?"),
			open("why", "Why would you like to work at Stackworks?"))
		f.at(t, "Berlin, Germany")
		f.patch(t, "/api/me", map[string]any{"currentLocation": map[string]any{"city": "Amsterdam", "country": "Netherlands"}})
		f.prepare(t)

		assertRow(t, f.field(t, "phone"), "Phone number", noteNoMyData)
		assertRow(t, f.field(t, "auth"), "authorization with none stated", noteNoMyData)
		assertRow(t, f.field(t, "reloc"), "relocation", "Left to you: relocation is not set in your profile")
		assertRow(t, f.field(t, "city"), "a place condition", "Does not apply: you are located in Netherlands. Type N/A if the form requires an answer.")
		reply := f.fill(t)
		for _, key := range []string{"phone", "auth", "reloc", "city"} {
			if _, ok := leftKeys(reply)[key]; !ok {
				t.Errorf("fill did not leave %s with the user", key)
			}
		}
		if why := f.field(t, "why"); why == nil || why["confirm"] != true {
			t.Errorf("the open question = %v, want its draft counted as an assumption", why)
		}
	})
}

func TestPastedPreparationFailureAndInterruptionOfferRetry(t *testing.T) {
	cards := []map[string]any{pastedQuestion(salaryQuestion), pastedQuestion(goQuestion), pastedQuestion(remoteQuestion)}
	afterAFailedRead := func(t *testing.T, f formFix) {
		t.Helper()
		f.site.mu.Lock()
		f.site.err = fetch.ErrOffline
		f.site.mu.Unlock()
		f.shortlist(t)
		waitFor(t, 5*time.Second, func() bool { return f.application(t)["state"] == "failed" })
		f.site.mu.Lock()
		f.site.err = nil
		f.site.mu.Unlock()
	}
	latestJob := func(t *testing.T, f formFix) (id int64, state string) {
		t.Helper()
		if err := f.d.QueryRow(`SELECT id, state FROM job WHERE kind='answer_stored' ORDER BY id DESC LIMIT 1`).Scan(&id, &state); err != nil {
			t.Fatal(err)
		}
		return id, state
	}

	t.Run("a failure without a reason shows the runner's sentence and retry prepares again", func(t *testing.T) {
		m := newBlockedDrafting(nil)
		m.failWith(runner.Permanent(errors.New("the provider broke")))
		f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
		f.knows(t, knownFact)
		afterAFailedRead(t, f)

		if view := f.useQuestions(t, cards...); view["state"] != "answering" || view["text"] != "Preparing answers…" {
			t.Errorf("view after a failed form read and a paste = %v %q, want answering with \"Preparing answers…\"", view["state"], view["text"])
		}
		m.release()
		view := f.prepared(t)
		id, state := latestJob(t, f)
		want := fmt.Sprintf("Failed; the log has the details under job #%d", id)
		if state != "failed" || view["state"] != "unchecked" || view["text"] != want || view["action"] != "Retry preparation" {
			t.Errorf("view after an unexplained failure = %v %q %v (job %s), want %q with Retry preparation", view["state"], view["text"], view["action"], state, want)
		}
		for _, label := range []string{salaryQuestion, goQuestion, remoteQuestion} {
			if card := f.fieldNamed(t, label); card["kind"] != "long_text" || len(card["values"].([]any)) != 0 || card["note"] != noteNoAnswer {
				t.Errorf("%q after a failure = %v, want an empty card with the note %q", label, card, noteNoAnswer)
			}
		}

		m.rearm()
		retried := f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/application/retry", f.vacancy), nil)
		if retried["state"] != "answering" || retried["text"] != "Preparing answers…" {
			t.Errorf("retry response = %v %q, want answering with \"Preparing answers…\"", retried["state"], retried["text"])
		}
		var queued int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='answer_stored' AND state IN ('queued','running')`).Scan(&queued)
		if queued != 1 {
			t.Errorf("answer_stored jobs waiting after retry = %d, want 1", queued)
		}
		m.release()
		if view := f.prepared(t); view["state"] != "ready" || fmt.Sprint(f.fieldNamed(t, goQuestion)["values"]) != "[A drafted answer for: "+goQuestion+"]" {
			t.Errorf("view after the retry finished = %v %q, want ready with the drafts", view["state"], view["text"])
		}
	})

	t.Run("a failure with a reason says it", func(t *testing.T) {
		f := newFormFixOn(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", func(d *db.DB, store *config.Store) modelSource {
			return models.NewGate(d, store, false, nil, nil)
		}, filepath.Join(t.TempDir(), "sifty.yaml"))
		afterAFailedRead(t, f)

		f.useQuestions(t, cards...)
		view := f.prepared(t)
		want := "Could not prepare answers: " + noKeySentence
		if view["state"] != "unchecked" || view["text"] != want || view["action"] != "Retry preparation" {
			t.Errorf("view after a refused preparation = %v %q %v, want %q with Retry preparation", view["state"], view["text"], view["action"], want)
		}
		for _, label := range []string{salaryQuestion, goQuestion, remoteQuestion} {
			if card := f.fieldNamed(t, label); card["kind"] != "long_text" || len(card["values"].([]any)) != 0 || card["note"] != noteNoAnswer || card["source"] != "" || card["confirm"] != false {
				t.Errorf("%q after a failure = %v, want an empty card with the note %q", label, card, noteNoAnswer)
			}
		}
	})

	t.Run("an interrupted preparation offers retry", func(t *testing.T) {
		dir := t.TempDir()
		seed, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
		if err != nil {
			t.Fatal(err)
		}
		addHarnessAccount(t, seed)
		vacancy := insertFullVacancy(t, seed, ashbyPage, "Backend Engineer", "Stackworks")
		var fields []formread.Field
		for _, label := range []string{salaryQuestion, goQuestion, remoteQuestion} {
			fields = append(fields, formread.NewField(label, false, nil))
			fields[len(fields)-1].Kind = formread.KindLongText
		}
		if err := formread.Save(context.Background(), seed, harnessID, vacancy, formread.Form{URL: ashbyPage, System: formread.SystemPage, Fields: fields}, formread.StateRead, "", time.Now()); err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC().Format(time.RFC3339)
		if _, err := seed.Exec(`INSERT INTO job (kind, subject, state, not_before, params, created, updated) VALUES ('answer_stored', ?, 'running', ?, '', ?, ?)`,
			runner.JobSubject(harnessID, vacancy), now, now, now); err != nil {
			t.Fatal(err)
		}
		seed.Close()

		port, cancel := startServer(t, dir, true)
		defer cancel()
		view, status := apiGet(t, fmt.Sprintf("http://127.0.0.1:%d", port), fmt.Sprintf("/api/vacancies/%d/application", vacancy))
		if status != http.StatusOK || view["state"] != "unchecked" || view["text"] != "Preparing answers was interrupted." || view["action"] != "Retry preparation" {
			t.Errorf("view after a restart = %d %v %q %v, want \"Preparing answers was interrupted.\" with Retry preparation", status, view["state"], view["text"], view["action"])
		}
		got, _ := view["fields"].([]any)
		if len(got) != 3 {
			t.Errorf("fields after a restart = %v, want the three cards", got)
		}
		for _, raw := range got {
			card := raw.(map[string]any)
			if vals, _ := card["values"].([]any); len(vals) != 0 || card["note"] != noteNoAnswer || card["source"] != "" || card["confirm"] != false {
				t.Errorf("%q after a restart = %v, want an empty card with the note %q", card["label"], card, noteNoAnswer)
			}
		}
	})
}
