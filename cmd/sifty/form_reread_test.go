package main

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/locate"
)

func TestAFailedReadingKeepsTheStoredFormAndSaysItCouldNotCheck(t *testing.T) {
	f, m := draftingFix(t, "Platform")
	f.shortlist(t)
	system := f.settled(t)["system"]
	story := f.field(t, "story")
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/vacancies/%d/application/fields/story", f.vacancy), map[string]any{"values": []string{"My own words."}, "revision": story["revision"]})
	f.site.answer(403, "")
	for _, address := range []string{"", "jobs@stackworks.example"} {
		if address != "" {
			if err := locate.SetEmail(context.Background(), f.d, vacancyCatalogue{f.d}, f.vacancy, address, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		drafted := len(m.asked())
		view := f.retry(t)
		text, _ := view["text"].(string)
		if view["state"] != "unchecked" || view["system"] != system || !strings.HasPrefix(text, "Could not check the form for changes: ") || fmt.Sprint(f.field(t, "story")["values"]) != "[My own words.]" || len(m.asked()) != drafted {
			t.Errorf("a blocked reading (address %q) = %v %v %q, story %v, drafting calls %d after %d; want the stored %v form, unchecked, with the user's answer, and no model call", address, view["state"], view["system"], text, f.field(t, "story"), len(m.asked()), drafted, system)
		}
	}
	f.site.answer(200, strings.TrimSuffix(ashbyForm, "\n]}]}}}}")+mailboxEntry)
	if view := f.retry(t); view["state"] != "ready" || view["text"] != "" {
		t.Errorf("a successful reading after a failed one = %v %q, want ready with no line", view["state"], view["text"])
	}
}

func (f formFix) aged(t *testing.T) {
	t.Helper()
	day := time.Now().Add(-25 * time.Hour).UTC().Format(time.RFC3339)
	if _, err := f.d.Exec(`UPDATE job SET updated=? WHERE kind='prepare'`, day); err != nil {
		t.Fatal(err)
	}
}

const nameAndMailboxForm = `{"data":{"jobPosting":{"applicationForm":{"sections":[{"fieldEntries":[
{"id":"e1","field":{"path":"_systemfield_name","title":"Name","type":"String"},"isRequired":true,"isHidden":null}` + mailboxEntry

func TestAFormReadMoreThanADayAgoIsReadAgainOnOpeningAndKeepsAFilledFieldItLost(t *testing.T) {
	f, _ := draftingFix(t, "Platform")
	f.shortlist(t)
	f.settled(t)
	story := f.field(t, "story")
	f.send(t, http.MethodPatch, fmt.Sprintf("/api/vacancies/%d/application/fields/story", f.vacancy), map[string]any{"values": []string{"My own words."}, "revision": story["revision"]})
	readings := func() int {
		var n int
		if err := f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='prepare'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if f.application(t); readings() != 1 {
		t.Errorf("opening a form read today queued a reading")
	}
	f.aged(t)
	f.site.answer(403, "")
	f.application(t)
	if view := f.settled(t); view["state"] != "unchecked" || !slices.Contains(fieldLines(view), "story|Tell us about a hard project|long_text|true|") || f.application(t) == nil || readings() != 2 {
		t.Errorf("a blocked re-read on opening = %v, fields %q, readings %d; want unchecked with the stored fields, and no reading on the next opening", view["state"], fieldLines(view), readings())
	}
	f.aged(t)
	f.site.answer(200, nameAndMailboxForm)
	release, _ := f.site.holdData()
	view := f.application(t)
	release()
	if view["state"] != "checking" || view["text"] != "Checking the form for changes…" || !slices.Contains(fieldLines(view), "story|Tell us about a hard project|long_text|true|") {
		t.Errorf("opening a form read a day ago = %v %q, fields %q; want checking, with the stored fields", view["state"], view["text"], fieldLines(view))
	}
	view = f.settled(t)
	if story := f.field(t, "story"); view["state"] != "ready" || story["removed"] != true || fmt.Sprint(story["values"]) != "[My own words.]" || f.application(t) == nil || readings() != 3 {
		t.Errorf("after the reading: %v, story %v, readings %d; want ready, the user's answer kept and marked removed, and no reading on the next opening", view["state"], story, readings())
	}
	decide := func(from string) {
		f.send(t, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", f.vacancy), map[string]any{"profile": 1, "from": from, "to": "applied"})
		f.aged(t)
		f.application(t)
	}
	for _, q := range []string{
		`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'applied', '', '2026-01-02T00:00:00Z') ON CONFLICT DO UPDATE SET stage='applied'`,
		`INSERT INTO application (vacancy, applied_at, profile, profile_name, on_fill) VALUES (?, '2026-01-02T00:00:00Z', 1, 'Me', 1)`,
	} {
		if _, err := f.d.Exec(q, f.vacancy); err != nil {
			t.Fatalf("seeding an earlier fill mark: %v", err)
		}
	}
	f.aged(t)
	if f.application(t); readings() != 4 {
		t.Errorf("opening the application of a vacancy marked applied only by an earlier fill press queued no reading")
	}
	f.settled(t)
	if decide("applied"); readings() != 4 {
		t.Errorf("opening the application of a vacancy applied to queued a reading")
	}
}

const extraQuestionEntry = `,
{"id":"e6","field":{"path":"why","title":"Why this team?","type":"LongText"},"isRequired":false,"isHidden":null}` + mailboxEntry

func TestACheckThatFindsTheSameFormAsksTheModelNothing(t *testing.T) {
	f, m := draftingFix(t, "Platform")
	m.empty, m.note = true, "Add: a hard project you led."
	f.shortlist(t)
	f.settled(t)
	drafted := len(m.asked())
	f.aged(t)
	f.application(t)
	f.settled(t)
	if n := len(m.asked()); n != drafted {
		t.Errorf("drafting calls after a re-read of the same form = %d, want %d", n, drafted)
	}
	f.site.answer(200, strings.TrimSuffix(ashbyForm, "\n]}]}}}}")+extraQuestionEntry)
	f.aged(t)
	f.application(t)
	f.settled(t)
	if n := len(m.asked()); n <= drafted {
		t.Errorf("drafting calls after a re-read that added a question = %d, want more than %d", n, drafted)
	}
}
