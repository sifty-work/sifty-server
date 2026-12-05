package main

import (
	"context"
	"encoding/json"
	"fmt"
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
		{"adjusted", []string{"seniority", "terms"}, "adjusted", "Dismissed — Seniority, Terms"},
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

	if _, err := d.Exec(`INSERT INTO account (login, password, created_at) VALUES ('other-fds', 'x', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO profile (account, data) VALUES (2, '{"name":"Other"}')`); err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		other := addInboxVacancy(t, d, fmt.Sprintf("https://jobs.example.com/fds-other%d", i), "Engineer", "CorpFDS")
		if _, err := d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (2, ?, 'dismissed', 'company', '2026-01-01')`, other); err != nil {
			t.Fatal(err)
		}
	}

	id := addInboxVacancy(t, d, "https://jobs.example.com/fds1", "Engineer", "CorpFDS")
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
	var sigs []string
	if row.signals != "" && row.signals != "null" {
		json.Unmarshal([]byte(row.signals), &sigs)
	}
	if slices.Contains(sigs, "company_seen_before") {
		t.Errorf("signals includes company_seen_before from other account's dismissals, want absent; signals = %v", sigs)
	}

	for i := range 2 {
		prior := addInboxVacancy(t, d, fmt.Sprintf("https://jobs.example.com/fds-prior%d", i), "Engineer", "CorpFDS")
		sendDecision(t, base, prior, map[string]any{"profile": 1, "from": "inbox", "to": "dismissed", "reasons": []string{"company"}})
	}
	id2 := addInboxVacancy(t, d, "https://jobs.example.com/fds2", "Engineer", "CorpFDS")
	_, status2 := sendDecision(t, base, id2, map[string]any{"profile": 1, "from": "inbox", "to": "dismissed"})
	if status2 != 200 {
		t.Fatalf("second decision: status %d, want 200", status2)
	}
	row2 := decisionRow(t, d, id2)
	var sigs2 []string
	if row2.signals != "" && row2.signals != "null" {
		json.Unmarshal([]byte(row2.signals), &sigs2)
	}
	if !slices.Contains(sigs2, "company_seen_before") {
		t.Errorf("signals = %v, want company_seen_before after two profile-1 company dismissals", sigs2)
	}
}

func TestVacancyDetailReturnsMarkedReasons(t *testing.T) {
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

}

func TestVacancyDetailCompanyMarkIsAccountScoped(t *testing.T) {
	d := openTestDB(t)
	enableDismissFlag(t, d)
	r := runner.New(d, nil, time.Now, nil)
	base := newRouteServer(t, d, r)

	if _, err := d.Exec(`INSERT INTO account (login, password, created_at) VALUES ('other-cms', 'x', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`INSERT INTO profile (account, data) VALUES (2, '{"name":"Other"}')`); err != nil {
		t.Fatal(err)
	}

	targetVacancy := addInboxVacancy(t, d, "https://jobs.example.com/cms1", "Engineer", "AcmeCo")
	sendDecision(t, base, targetVacancy, map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"})

	for i := range 2 {
		other := addInboxVacancy(t, d, fmt.Sprintf("https://jobs.example.com/cms-other%d", i), "Engineer", "AcmeCo")
		if _, err := d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (2, ?, 'dismissed', 'company', '2026-01-01')`, other); err != nil {
			t.Fatal(err)
		}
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
	if companyMark["marked"] == true {
		t.Errorf("company mark = true from other account's dismissals, want false")
	}

	for i := range 2 {
		other := addInboxVacancy(t, d, fmt.Sprintf("https://jobs.example.com/cms-p1%d", i), "Engineer", "AcmeCo")
		sendDecision(t, base, other, map[string]any{"profile": 1, "from": "inbox", "to": "dismissed", "reasons": []string{"company"}})
	}

	marks2 := vacancyMarks(t, base, targetVacancy)
	var companyMark2 map[string]any
	for _, m := range marks2 {
		if entry, _ := m.(map[string]any); entry["code"] == "company" {
			companyMark2 = entry
		}
	}
	if companyMark2 == nil {
		t.Fatal("company mark not found after seeding profile-1 dismissals")
	}
	if companyMark2["marked"] != true {
		t.Errorf("company mark marked = %v after two profile-1 dismissals, want true", companyMark2["marked"])
	}
}
