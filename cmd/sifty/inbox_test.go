package main

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type decisionData struct {
	reasons string
	signals string
	outcome string
}

func decisionRow(t *testing.T, d *db.DB, vacancy int64) decisionData {
	t.Helper()
	var r decisionData
	d.QueryRow(`SELECT COALESCE(reasons,''), COALESCE(signals,''), COALESCE(outcome,'') FROM decision WHERE vacancy=?`, vacancy).Scan(&r.reasons, &r.signals, &r.outcome)
	return r
}

func addInboxVacancy(t *testing.T, d *db.DB, url, title, company string) int64 {
	t.Helper()
	id, _, err := catalog.New(d, time.Now).Upsert(context.Background(), listing.Posting{
		URL: url, Title: title, Company: company, TextState: listing.TextFull, Text: "Description.",
	}, "src")
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	return id
}

func enableDismissFlag(t *testing.T, d *db.DB) {
	t.Helper()
	if _, err := d.Exec(`INSERT INTO feature_flag (name, enabled) VALUES (?, 1) ON CONFLICT(name) DO UPDATE SET enabled=1`, features.DismissReasons); err != nil {
		t.Fatalf("enable flag: %v", err)
	}
}

func sendDecision(t *testing.T, base string, id int64, body map[string]any) (map[string]any, int) {
	t.Helper()
	return apiSend(t, "POST", base, fmt.Sprintf("/api/vacancies/%d/decision", id), body)
}

func vacancyMarks(t *testing.T, base string, id int64) []any {
	t.Helper()
	view, status := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
	if status != 200 {
		t.Fatalf("GET vacancy %d: status %d", id, status)
	}
	actions, _ := view["actions"].([]any)
	for _, a := range actions {
		if m, _ := a.(map[string]any); m["key"] == "dismiss" {
			marks, _ := m["marks"].([]any)
			return marks
		}
	}
	return nil
}

func TestInboxDecisionStoresReasonsAndSignals(t *testing.T) {
	for _, tc := range []struct {
		name       string
		reasons    []string
		outcome    string
		wantStatus string
	}{
		{"accepted", []string{"title"}, "accepted", "Dismissed — Title"},
		{"adjusted", []string{"seniority", "terms"}, "adjusted", "Dismissed — Seniority, Terms"},
		{"own", []string{"company"}, "own", "Dismissed — Company"},
		{"empty reasons", []string{}, "", "Dismissed"},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			d := openTestDB(t)
			r := runner.New(d, nil, time.Now, nil)
			base := newRouteServer(t, d, r)
			id := addInboxVacancy(t, d, "https://jobs.example.com/dsr-"+tc.name, "Engineer", "Corp")
			sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
			_, status := sendDecision(t, base, id, map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reasons": tc.reasons, "outcome": tc.outcome})
			if status != 200 {
				t.Fatalf("decision: status %d, want 200", status)
			}
			row := decisionRow(t, d, id)
			var gotReasons []string
			if row.reasons != "" {
				json.Unmarshal([]byte(row.reasons), &gotReasons)
			}
			if !slices.Equal(gotReasons, tc.reasons) {
				t.Errorf("reasons = %v, want %v", gotReasons, tc.reasons)
			}
			if tc.outcome != "" && row.outcome != tc.outcome {
				t.Errorf("outcome = %q, want %q", row.outcome, tc.outcome)
			}
			view, _ := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
			if got, _ := view["status"].(string); got != tc.wantStatus {
				t.Errorf("status = %q, want %q", got, tc.wantStatus)
			}
		})
	}
}

func TestInboxFastDismissStoresSignalsOnly(t *testing.T) {
	d := openTestDB(t)
	r := runner.New(d, nil, time.Now, nil)
	base := newRouteServer(t, d, r)
	id := addInboxVacancy(t, d, "https://jobs.example.com/fds1", "Engineer", "CorpFDS")
	for i := range 2 {
		other := addInboxVacancy(t, d, fmt.Sprintf("https://jobs.example.com/fds-co%d", i), "Engineer", "CorpFDS")
		sendDecision(t, base, other, map[string]any{"profile": 1, "from": "inbox", "to": "dismissed", "reasons": []string{"company"}})
	}
	_, status := sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "dismissed"})
	if status != 200 {
		t.Fatalf("decision: status %d, want 200", status)
	}
	row := decisionRow(t, d, id)
	if row.reasons != "" && row.reasons != "null" {
		t.Errorf("reasons = %q, want empty for fast dismiss", row.reasons)
	}
	if row.outcome != "" {
		t.Errorf("outcome = %q, want empty for fast dismiss", row.outcome)
	}
	if row.signals == "" {
		t.Errorf("signals column not written for new decision")
	}
}

func TestInboxDecisionRefusesLegacyCodeAsNewReason(t *testing.T) {
	d := openTestDB(t)
	r := runner.New(d, nil, time.Now, nil)
	base := newRouteServer(t, d, r)
	id := addInboxVacancy(t, d, "https://jobs.example.com/lcr1", "Engineer", "Corp")
	sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
	_, status := sendDecision(t, base, id, map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reasons": []string{"not_interested"}})
	if status != 422 {
		t.Errorf("reasons [not_interested]: status %d, want 422", status)
	}
}

func TestInboxDecisionRefusesClosedFromInbox(t *testing.T) {
	d := openTestDB(t)
	r := runner.New(d, nil, time.Now, nil)
	base := newRouteServer(t, d, r)

	t.Run("from inbox refused", func(t *testing.T) {
		id := addInboxVacancy(t, d, "https://jobs.example.com/cfi1", "Engineer", "Corp")
		_, status := sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "dismissed", "reasons": []string{"closed"}})
		if status != 422 {
			t.Errorf("reasons [closed] from inbox: status %d, want 422", status)
		}
	})

	t.Run("from shortlist accepted", func(t *testing.T) {
		id := addInboxVacancy(t, d, "https://jobs.example.com/cfs1", "Engineer", "Corp")
		sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
		_, status := sendDecision(t, base, id, map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reasons": []string{"closed"}})
		if status != 200 {
			t.Errorf("reasons [closed] from shortlist: status %d, want 200", status)
		}
	})
}

func TestInboxDecisionRefusesUnknownReason(t *testing.T) {
	d := openTestDB(t)
	r := runner.New(d, nil, time.Now, nil)
	base := newRouteServer(t, d, r)
	id := addInboxVacancy(t, d, "https://jobs.example.com/ukr1", "Engineer", "Corp")
	sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
	_, status := sendDecision(t, base, id, map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reasons": []string{"bad_code"}})
	if status != 422 {
		t.Errorf("reasons [bad_code]: status %d, want 422", status)
	}
}

func TestVacancyDetailReturnsMarkedReasons(t *testing.T) {
	wantCodes := []string{"title", "seniority", "requirements", "terms", "company", "closed", "not_found"}

	t.Run("flag off no marks", func(t *testing.T) {
		d := openTestDB(t)
		r := runner.New(d, nil, time.Now, nil)
		base := newRouteServer(t, d, r)
		id := addInboxVacancy(t, d, "https://jobs.example.com/vmr1", "Engineer", "Corp")
		sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
		if marks := vacancyMarks(t, base, id); marks != nil {
			t.Errorf("flag off: marks = %v, want nil", marks)
		}
	})

	t.Run("flag on marks list present", func(t *testing.T) {
		d := openTestDB(t)
		enableDismissFlag(t, d)
		r := runner.New(d, nil, time.Now, nil)
		base := newRouteServer(t, d, r)
		id := addInboxVacancy(t, d, "https://jobs.example.com/vmr2", "Engineer", "Corp")
		sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
		marks := vacancyMarks(t, base, id)
		if len(marks) != len(wantCodes) {
			t.Fatalf("flag on: marks = %v, want %d entries", marks, len(wantCodes))
		}
		for i, code := range wantCodes {
			got, _ := marks[i].(map[string]any)
			if got["code"] != code {
				t.Errorf("mark %d: code = %v, want %q", i, got["code"], code)
			}
		}
	})

	t.Run("flag on no failing tile not flagged", func(t *testing.T) {
		d := openTestDB(t)
		enableDismissFlag(t, d)
		r := runner.New(d, nil, time.Now, nil)
		base := newRouteServer(t, d, r)
		id := addInboxVacancy(t, d, "https://jobs.example.com/vmr3", "Engineer", "Corp")
		sendDecision(t, base, id, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
		marks := vacancyMarks(t, base, id)
		for i, m := range marks {
			got, _ := m.(map[string]any)
			if got["marked"] == true {
				t.Errorf("mark %d (code %v) unexpectedly marked with no fit signals", i, got["code"])
			}
		}
	})
}

func serveWithVacanciesAndFlag(t *testing.T, profile, me, flagName string, vs []mustVacancy) (string, []int64) {
	t.Helper()
	dir := t.TempDir()
	seed, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open seed db: %v", err)
	}
	addHarnessAccount(t, seed)
	if _, err := seed.Exec(`UPDATE profile SET data=? WHERE id=1`, profile); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Exec(`INSERT INTO me (account, data) VALUES (1, ?)`, me); err != nil {
		t.Fatal(err)
	}
	if _, err := seed.Exec(`INSERT INTO feature_flag (name, enabled) VALUES (?, 1) ON CONFLICT(name) DO UPDATE SET enabled=1`, flagName); err != nil {
		t.Fatalf("enable flag: %v", err)
	}
	var ids []int64
	for i, v := range vs {
		id, _, err := catalog.New(seed, time.Now).Upsert(context.Background(), listing.Posting{
			URL: fmt.Sprintf("https://jobs.example.com/flagged%d", i), Title: v.title, Company: "Stackworks", TextState: listing.TextFull, Text: v.text,
		}, "src")
		if err != nil {
			t.Fatalf("upsert: %v", err)
		}
		ids = append(ids, id)
	}
	seed.Close()
	port, cancel := startServer(t, dir, true)
	t.Cleanup(cancel)
	probe, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open probe db: %v", err)
	}
	t.Cleanup(func() { probe.Close() })
	waitFor(t, 10*time.Second, func() bool {
		var scored, active int
		probe.QueryRow(`SELECT count(*) FROM fit WHERE state='scored'`).Scan(&scored)
		probe.QueryRow(`SELECT count(*) FROM job WHERE state IN ('queued','running')`).Scan(&active)
		return scored == len(vs) && active == 0
	})
	return fmt.Sprintf("http://127.0.0.1:%d", port), ids
}

func TestVacancyDetailMarksTitleWhenNoRoleMatch(t *testing.T) {
	base, ids := serveWithVacanciesAndFlag(t,
		`{"name":"Dev","targetRoles":["Engineer"]}`,
		`{}`,
		features.DismissReasons,
		[]mustVacancy{{"Sales Manager", "<p>Looking for a sales manager to grow our business.</p>"}})
	apiSend(t, "POST", base, fmt.Sprintf("/api/vacancies/%d/decision", ids[0]), map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})
	view, status := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d?profile=1", ids[0]))
	if status != 200 {
		t.Fatalf("GET vacancy: status %d", status)
	}
	actions, _ := view["actions"].([]any)
	var titleMark map[string]any
	for _, a := range actions {
		if m, _ := a.(map[string]any); m["key"] == "dismiss" {
			for _, mk := range m["marks"].([]any) {
				if entry, _ := mk.(map[string]any); entry["code"] == "title" {
					titleMark = entry
				}
			}
		}
	}
	if titleMark == nil {
		t.Fatal("title mark not found in marks list")
	}
	if titleMark["marked"] != true {
		t.Errorf("title mark marked = %v, want true (Sales Manager does not match Engineer)", titleMark["marked"])
	}
}

func TestVacancyDetailCompanyMarkIsAccountScoped(t *testing.T) {
	d := openTestDB(t)
	enableDismissFlag(t, d)
	r := runner.New(d, nil, time.Now, nil)
	base := newRouteServer(t, d, r)

	targetVacancy := addInboxVacancy(t, d, "https://jobs.example.com/cms1", "Engineer", "AcmeCo")
	sendDecision(t, base, targetVacancy, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})

	for i := range 2 {
		other := addInboxVacancy(t, d, fmt.Sprintf("https://jobs.example.com/cms-other%d", i), "Engineer", "AcmeCo")
		sendDecision(t, base, other, map[string]any{"profile": 1, "from": "inbox", "to": "dismissed", "reasons": []string{"company"}})
	}

	marks := vacancyMarks(t, base, targetVacancy)
	var companyMark map[string]any
	for _, m := range marks {
		if entry, _ := m.(map[string]any); entry["code"] == "company" {
			companyMark = entry
		}
	}
	if companyMark == nil {
		t.Fatal("company mark not found")
	}
	if companyMark["marked"] != true {
		t.Errorf("company mark marked = %v after 2 prior dismissals, want true", companyMark["marked"])
	}
}
