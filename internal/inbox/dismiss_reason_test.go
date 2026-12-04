package inbox_test

import (
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestNotForMeOffersTheReasonCodesAndAlreadyApplied(t *testing.T) {
	t.Run("flag off reasons list", func(t *testing.T) {
		d := openTestDB(t)
		id := add(t, newCat(d), post("https://example.com/jobs/nfm1", "Role", "Co"))
		decide(t, d, id, "shortlist", "")
		b, _ := apiGetRaw(t, newTestServer(t, d), fmt.Sprintf("/api/vacancies/%d?profile=1", id))
		var reasons []any
		var marks []any
		for _, a := range b["actions"].([]any) {
			m := a.(map[string]any)
			if m["key"] == "dismiss" {
				reasons, _ = m["reasons"].([]any)
				marks, _ = m["marks"].([]any)
			}
		}
		wantReasons := []map[string]any{
			{"label": "Not interested", "reason": "not_interested"},
			{"label": "I don't qualify", "reason": "not_qualified"},
			{"label": "Closed or outdated", "reason": "closed"},
			{"label": "Already applied", "to": "applied"},
		}
		if len(reasons) != len(wantReasons) {
			t.Fatalf("reasons = %v, want %d choices", reasons, len(wantReasons))
		}
		for i, w := range wantReasons {
			got := reasons[i].(map[string]any)
			for k, v := range w {
				if got[k] != v {
					t.Errorf("choice %d field %q = %v, want %v", i, k, got[k], v)
				}
			}
		}
		if marks != nil {
			t.Errorf("marks should be absent when flag is off, got %v", marks)
		}
	})

	t.Run("flag on reasons list", func(t *testing.T) {
		d := openTestDB(t)
		if _, err := d.Exec(`INSERT INTO feature_flag (name, enabled) VALUES ('dismiss_reasons_v1', 1) ON CONFLICT(name) DO UPDATE SET enabled=1`); err != nil {
			t.Fatalf("enable flag: %v", err)
		}
		id := add(t, newCat(d), post("https://example.com/jobs/nfm2", "Role", "Co"))
		decide(t, d, id, "shortlist", "")
		b, _ := apiGetRaw(t, newTestServer(t, d), fmt.Sprintf("/api/vacancies/%d?profile=1", id))
		var reasons []any
		for _, a := range b["actions"].([]any) {
			m := a.(map[string]any)
			if m["key"] == "dismiss" {
				reasons, _ = m["reasons"].([]any)
			}
		}
		wantCodes := []string{"title", "seniority", "requirements", "terms", "company", "closed", "not_found"}
		if len(reasons) != len(wantCodes) {
			t.Fatalf("flag on: reasons = %v, want %d choices", reasons, len(wantCodes))
		}
		for i, code := range wantCodes {
			got := reasons[i].(map[string]any)
			if got["reason"] != code {
				t.Errorf("choice %d: reason = %v, want %q", i, got["reason"], code)
			}
		}
	})
}

func TestADismissReasonMustBeOneOfTheCodes(t *testing.T) {
	d := openTestDB(t)
	cat := newCat(d)
	ts := newTestServer(t, d)
	move := func(id int64, reason string) int {
		_, status := apiJSON(t, ts, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", id),
			map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reason": reason})
		return status
	}
	for i, tc := range []string{"free text", "not_suitable", "Closed"} {
		id := add(t, cat, post(fmt.Sprintf("https://example.com/jobs/dr%d", i), "Role", "Co"))
		decide(t, d, id, "shortlist", "")
		if status := move(id, tc); status != http.StatusUnprocessableEntity {
			t.Errorf("reason %q: status %d, want 422", tc, status)
		}
	}
	for code, label := range map[string]string{"not_interested": "Not interested", "not_qualified": "I don't qualify", "closed": "Closed or outdated"} {
		id := add(t, cat, post("https://example.com/jobs/dr-"+code, "Role", "Co"))
		decide(t, d, id, "shortlist", "")
		if status := move(id, code); status != http.StatusOK {
			t.Errorf("code %s: status %d, want 200", code, status)
			continue
		}
		b, _ := apiGetRaw(t, ts, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
		if got, _ := b["status"].(string); got != "Dismissed — "+label {
			t.Errorf("code %s: status = %q, want %q", code, got, "Dismissed — "+label)
		}
	}

	t.Run("new reasons field accepts new codes", func(t *testing.T) {
		for i, code := range []string{"title", "seniority", "requirements", "terms", "company", "not_found"} {
			id := add(t, cat, post(fmt.Sprintf("https://example.com/jobs/drn%d", i), "Role", "Co"))
			decide(t, d, id, "shortlist", "")
			_, status := apiJSON(t, ts, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", id),
				map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reasons": []string{code}})
			if status != http.StatusOK {
				t.Errorf("reasons [%q]: status %d, want 200", code, status)
			}
		}
	})

	t.Run("not_found accepted from inbox", func(t *testing.T) {
		id := add(t, cat, post("https://example.com/jobs/drni", "Role", "Co"))
		_, status := apiJSON(t, ts, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", id),
			map[string]any{"profile": 1, "from": "inbox", "to": "dismissed", "reasons": []string{"not_found"}})
		if status != http.StatusOK {
			t.Errorf("not_found from inbox: status %d, want 200", status)
		}
	})

	t.Run("new reasons field rejects legacy codes", func(t *testing.T) {
		for i, code := range []string{"not_interested", "not_qualified"} {
			id := add(t, cat, post(fmt.Sprintf("https://example.com/jobs/drl%d", i), "Role", "Co"))
			decide(t, d, id, "shortlist", "")
			_, status := apiJSON(t, ts, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", id),
				map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reasons": []string{code}})
			if status != http.StatusUnprocessableEntity {
				t.Errorf("reasons [%q]: status %d, want 422", code, status)
			}
		}
	})
}

func TestOldDismissReasonsAreReadAsCodesAfterTheMigration(t *testing.T) {
	before := fstest.MapFS{}
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "061" {
			break
		}
		data, err := fs.ReadFile(db.Migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		before[name] = &fstest.MapFile{Data: data}
	}
	path := filepath.Join(t.TempDir(), "test.db")
	old, err := db.Open(path, before)
	if err != nil {
		t.Fatalf("open before: %v", err)
	}
	seedAccount(t, old)
	cat := newCat(old)
	reasons := []string{"vacancy is closed", "vacancy is stale", "not suitable", "got rejected by phone", "not_qualified", "not_interested"}
	ids := make([]int64, len(reasons))
	for i, r := range reasons {
		ids[i] = add(t, cat, post(fmt.Sprintf("https://example.com/jobs/old%d", i), "Role", "Co"))
		decide(t, old, ids[i], "dismissed", r)
	}
	old.Close()

	d, err := db.Open(path, db.Migrations)
	if err != nil {
		t.Fatalf("open after: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	ts := newTestServer(t, d)
	want := []string{"Dismissed — Closed or outdated", "Dismissed — Closed or outdated", "Dismissed — Not suitable", "Dismissed — got rejected by phone", "Dismissed — I don't qualify", "Dismissed — Not interested"}
	for i, id := range ids {
		b, _ := apiGetRaw(t, ts, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
		if got, _ := b["status"].(string); got != want[i] {
			t.Errorf("%q reads %q, want %q", reasons[i], got, want[i])
		}
	}
}
