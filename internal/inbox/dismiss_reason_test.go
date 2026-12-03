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
	d := openTestDB(t)
	id := add(t, newCat(d), post("https://example.com/jobs/nfm1", "Role", "Co"))
	decide(t, d, id, "shortlist", "")
	b, _ := apiGetRaw(t, newTestServer(t, d), fmt.Sprintf("/api/vacancies/%d?profile=1", id))
	var reasons []any
	for _, a := range b["actions"].([]any) {
		m := a.(map[string]any)
		if m["key"] == "dismiss" {
			reasons, _ = m["reasons"].([]any)
		}
	}
	want := []map[string]any{
		{"label": "Not interested", "reason": "not_interested"},
		{"label": "I don't qualify", "reason": "not_qualified"},
		{"label": "Closed or outdated", "reason": "closed"},
		{"label": "Already applied", "to": "applied"},
	}
	if len(reasons) != len(want) {
		t.Fatalf("reasons = %v, want %d choices", reasons, len(want))
	}
	for i, w := range want {
		got := reasons[i].(map[string]any)
		if len(got) != len(w) {
			t.Errorf("choice %d = %v, want %v", i, got, w)
		}
		for k, v := range w {
			if got[k] != v {
				t.Errorf("choice %d = %v, want %v", i, got, w)
			}
		}
	}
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
	reasons := []string{"vacancy is closed", "vacancy is stale", "not suitable", "got rejected by phone"}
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
	want := []string{"Dismissed — Closed or outdated", "Dismissed — Closed or outdated", "Dismissed — Not suitable", "Dismissed — got rejected by phone"}
	for i, id := range ids {
		b, _ := apiGetRaw(t, ts, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
		if got, _ := b["status"].(string); got != want[i] {
			t.Errorf("%q reads %q, want %q", reasons[i], got, want[i])
		}
	}
}
