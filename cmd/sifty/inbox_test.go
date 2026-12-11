package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type dismissFix struct {
	d    *db.DB
	base string
	n    int
}

func newDismissFix(t *testing.T) *dismissFix {
	t.Helper()
	d := openTestDB(t)
	on := true
	if err := features.New(d, nil).Set(context.Background(), features.DismissReasons, features.FlagChange{Global: &on}); err != nil {
		t.Fatalf("turn the flag on: %v", err)
	}
	return &dismissFix{d: d, base: newRouteServer(t, d, runner.New(d, nil, time.Now, nil))}
}

func (f *dismissFix) vacancy(t *testing.T, title, company string) int64 {
	t.Helper()
	f.n++
	id, _, err := newCatalog(f.d, time.Now).Upsert(context.Background(), listing.Posting{
		URL: fmt.Sprintf("https://jobs.example.com/dismiss-%d", f.n), Title: title, Company: company, TextState: listing.TextFull, Text: "Description.",
	}, "src")
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	return id
}

func (f *dismissFix) decide(t *testing.T, profile, id int64, from, to string, extra map[string]any) (map[string]any, int) {
	t.Helper()
	body := map[string]any{"profile": profile, "from": from, "to": to}
	for k, v := range extra {
		body[k] = v
	}
	return apiSend(t, "POST", f.base, fmt.Sprintf("/api/vacancies/%d/decision", id), body)
}

func (f *dismissFix) dismiss(t *testing.T, profile, id int64, extra map[string]any) {
	t.Helper()
	if out, status := f.decide(t, profile, id, "inbox", "dismissed", extra); status != 200 {
		t.Fatalf("dismiss %d: status %d: %v", id, status, out)
	}
}

type storedDecision struct{ reasons, signals, outcome sql.NullString }

func (f *dismissFix) stored(t *testing.T, profile, id int64) storedDecision {
	t.Helper()
	var s storedDecision
	if err := f.d.QueryRow(`SELECT reasons, signals, outcome FROM decision WHERE profile=? AND vacancy=?`, profile, id).Scan(&s.reasons, &s.signals, &s.outcome); err != nil {
		t.Fatalf("read the decision of %d: %v", id, err)
	}
	return s
}

func (f *dismissFix) view(t *testing.T, profile, id int64) map[string]any {
	t.Helper()
	view, status := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d?profile=%d", id, profile))
	if status != 200 {
		t.Fatalf("GET vacancy %d: status %d", id, status)
	}
	return view
}

func (f *dismissFix) mark(t *testing.T, profile, id int64, code string) map[string]any {
	t.Helper()
	actions, _ := f.view(t, profile, id)["actions"].([]any)
	for _, a := range actions {
		if m, _ := a.(map[string]any); m["key"] == "dismiss" {
			marks, _ := m["marks"].([]any)
			for _, mk := range marks {
				if entry, _ := mk.(map[string]any); entry["code"] == code {
					return entry
				}
			}
		}
	}
	t.Fatalf("vacancy %d has no %s mark", id, code)
	return nil
}

func nullText(s sql.NullString) string {
	if !s.Valid {
		return "NULL"
	}
	return s.String
}

func TestCompanyMarkCountsOnlyThisProfile(t *testing.T) {
	f := newDismissFix(t)
	own := []any{"company"}
	f.d.Exec(`INSERT INTO account (login, password, created_at) VALUES ('other-account', 'x', '2026-01-01')`)
	f.d.Exec(`INSERT INTO profile (account, data) VALUES (2, '{"name":"Elsewhere"}')`)
	f.d.Exec(`INSERT INTO profile (account, data) VALUES (1, '{"name":"Second"}')`)
	var elsewhere, second int64
	f.d.QueryRow(`SELECT id FROM profile WHERE account=2`).Scan(&elsewhere)
	f.d.QueryRow(`SELECT id FROM profile WHERE data LIKE '%Second%'`).Scan(&second)
	for range 2 {
		f.dismiss(t, 1, f.vacancy(t, "Engineer", "Acme"), map[string]any{"reasons": own, "outcome": "own"})
	}
	for range 3 {
		id := f.vacancy(t, "Engineer", "Acme")
		f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reasons, decided_at) VALUES (?, ?, 'dismissed', '["company"]', '2026-01-01')`, elsewhere, id)
	}
	f.dismiss(t, second, f.vacancy(t, "Engineer", "Acme"), map[string]any{"reasons": own, "outcome": "own"})

	target := f.vacancy(t, "Engineer", "Acme")
	if m := f.mark(t, 1, target, "company"); m["marked"] != true || m["why"] != "You've passed on 2 roles from Acme before." {
		t.Errorf("company mark of this profile = %v, want marked with the count of its own two dismissals", m)
	}
	if m := f.mark(t, second, target, "company"); m["marked"] != false {
		t.Errorf("company mark of the other profile = %v, want not marked on one dismissal of its own", m)
	}
	f.dismiss(t, second, target, nil)
	if got := nullText(f.stored(t, second, target).signals); got != "[]" {
		t.Errorf("signals of the other profile = %s, want [] without company_seen_before", got)
	}
}

func TestNotForMeStoresReasonsAndOutcome(t *testing.T) {
	f := newDismissFix(t)
	for _, c := range []struct {
		name, reasons, outcome, status string
		body                           map[string]any
	}{
		{"accepted", `["title","terms"]`, "accepted", "Dismissed — Title, Terms", map[string]any{"reasons": []string{"title", "terms"}, "outcome": "accepted"}},
		{"adjusted", `["title","terms"]`, "adjusted", "Dismissed — Title, Terms", map[string]any{"reasons": []string{"title", "terms"}, "outcome": "adjusted"}},
		{"no ticks", `[]`, "own", "Dismissed", map[string]any{"reasons": []string{}, "outcome": "own"}},
		{"fast Dismiss", "NULL", "NULL", "Dismissed", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := f.vacancy(t, "Engineer", "Corp")
			f.dismiss(t, 1, id, c.body)
			s := f.stored(t, 1, id)
			if nullText(s.reasons) != c.reasons || nullText(s.outcome) != c.outcome {
				t.Errorf("stored reasons %s and outcome %s, want %s and %s", nullText(s.reasons), nullText(s.outcome), c.reasons, c.outcome)
			}
			if got, _ := f.view(t, 1, id)["status"].(string); got != c.status {
				t.Errorf("status = %q, want %q", got, c.status)
			}
		})
	}
	var history []string
	entries, _ := f.view(t, 1, f.vacancy(t, "Engineer", "Corp"))["history"].([]any)
	for _, e := range entries {
		history = append(history, e.(map[string]any)["status"].(string))
	}
	if got, want := strings.Join(history, " | "), "Dismissed | Dismissed | Dismissed — Title, Terms | Dismissed — Title, Terms"; got != want {
		t.Errorf("Your history of the company = %q, want %q (newest first)", got, want)
	}

	earlier := f.vacancy(t, "Engineer", "Legacy Co")
	f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reasons, decided_at) VALUES (1, ?, 'dismissed', '["requirements","terms"]', '2026-01-01')`, earlier)
	const legacy = "Dismissed — Requirements, Terms"
	if got, _ := f.view(t, 1, earlier)["status"].(string); got != legacy {
		t.Errorf("status of a dismissal stored with requirements = %q, want %q", got, legacy)
	}
	var legacyHistory []string
	other, _ := f.view(t, 1, f.vacancy(t, "Designer", "Legacy Co"))["history"].([]any)
	for _, e := range other {
		legacyHistory = append(legacyHistory, e.(map[string]any)["status"].(string))
	}
	if got := strings.Join(legacyHistory, " | "); got != legacy {
		t.Errorf("Your history of the company with that dismissal = %q, want %q", got, legacy)
	}
}

func TestDismissReasonsRefusals(t *testing.T) {
	f := newDismissFix(t)
	for _, c := range []struct {
		name, to, sentence string
		reasons            any
		outcome            string
	}{
		{"unknown code", "dismissed", "Unknown reason: unknown.", []string{"unknown"}, "own"},
		{"legacy code", "dismissed", "Reason not_interested is no longer offered; use the current reasons.", []string{"not_interested"}, "own"},
		{"closed from Inbox", "dismissed", "Reason closed is not offered for a role in inbox.", []string{"closed"}, "own"},
		{"reasons on a move to Shortlist", "shortlist", "Reasons and an outcome go only with a dismissal.", []string{"title"}, ""},
		{"outcome on a move to Shortlist", "shortlist", "Reasons and an outcome go only with a dismissal.", nil, "own"},
		{"outcome maybe", "dismissed", "Outcome must be one of: accepted, adjusted, own.", []string{}, "maybe"},
		{"outcome without a list", "dismissed", "An outcome needs a list of reasons, which may be empty.", nil, "own"},
	} {
		t.Run(c.name, func(t *testing.T) {
			id := f.vacancy(t, "Engineer", "Corp")
			body := map[string]any{}
			if c.reasons != nil {
				body["reasons"] = c.reasons
			}
			if c.outcome != "" {
				body["outcome"] = c.outcome
			}
			out, status := f.decide(t, 1, id, "inbox", c.to, body)
			if status != 422 || out["error"] != c.sentence {
				t.Errorf("status %d, error %q, want 422 and %q", status, out["error"], c.sentence)
			}
			var n int
			f.d.QueryRow(`SELECT count(*) FROM decision WHERE vacancy=?`, id).Scan(&n)
			if n != 0 {
				t.Errorf("%d decision rows stored for a refused request, want none", n)
			}
		})
	}
}

func TestEveryDismissStoresFiredSignals(t *testing.T) {
	f := newDismissFix(t)
	if _, err := f.d.Exec(`UPDATE profile SET data='{"name":"P","targetRoles":["Gardener"]}' WHERE id=1`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		f.dismiss(t, 1, f.vacancy(t, "Gardener", "Initech"), map[string]any{"reasons": []string{"company"}, "outcome": "own"})
	}
	withReasons := f.vacancy(t, "Staff Engineer", "Globex")
	fast := f.vacancy(t, "Staff Engineer", "Initech")
	swipe := f.vacancy(t, "Staff Engineer", "Umbrella")
	none := f.vacancy(t, "Gardener", "Hooli")
	f.dismiss(t, 1, withReasons, map[string]any{"reasons": []string{"title"}, "outcome": "accepted"})
	f.dismiss(t, 1, fast, nil)
	if _, status := f.decide(t, 1, swipe, "inbox", "shortlist", nil); status != 200 {
		t.Fatalf("shortlist: status %d", status)
	}
	if _, status := f.decide(t, 1, swipe, "shortlist", "dismissed", nil); status != 200 {
		t.Fatalf("swipe dismiss: status %d", status)
	}
	f.dismiss(t, 1, none, nil)
	for name, want := range map[string]struct {
		id      int64
		signals string
	}{
		"with reasons":   {withReasons, `["role"]`},
		"fast Dismiss":   {fast, `["role","company_seen_before"]`},
		"swipe":          {swipe, `["role"]`},
		"nothing failed": {none, `[]`},
	} {
		if got := nullText(f.stored(t, 1, want.id).signals); got != want.signals {
			t.Errorf("%s: signals %s, want %s", name, got, want.signals)
		}
	}
	if s := f.stored(t, 1, fast); s.reasons.Valid || s.outcome.Valid {
		t.Errorf("fast Dismiss stored reasons %v and outcome %v, want none", s.reasons, s.outcome)
	}
}
