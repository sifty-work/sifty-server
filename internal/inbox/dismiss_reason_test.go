package inbox_test

import (
	"context"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/facts"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

func dismissAction(t *testing.T, ts *httptest.Server, id int64) map[string]any {
	t.Helper()
	b, _ := apiGetRaw(t, ts, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
	for _, a := range b["actions"].([]any) {
		if m := a.(map[string]any); m["key"] == "dismiss" {
			return m
		}
	}
	t.Fatalf("vacancy %d has no dismiss action", id)
	return nil
}

func statusOf(t *testing.T, ts *httptest.Server, id int64) string {
	t.Helper()
	b, _ := apiGetRaw(t, ts, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
	status, _ := b["status"].(string)
	return status
}

func TestDismissReasonsFlagOffKeepsLegacyDismissal(t *testing.T) {
	d := openTestDB(t)
	cat := newCat(d)
	ts := newTestServer(t, d)
	id := add(t, cat, post("https://example.com/jobs/nfm1", "Role", "Co"))
	decide(t, d, id, "shortlist", "")
	action := dismissAction(t, ts, id)
	if marks, has := action["marks"]; has {
		t.Errorf("marks = %v, want none while the flag is off", marks)
	}
	want := []map[string]any{
		{"label": "Not interested", "reason": "not_interested"},
		{"label": "I don't qualify", "reason": "not_qualified"},
		{"label": "Closed or outdated", "reason": "closed"},
		{"label": "Already applied", "to": "applied"},
	}
	reasons, _ := action["reasons"].([]any)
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
	if _, status := apiJSON(t, ts, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/decision", id),
		map[string]any{"profile": 1, "from": "shortlist", "to": "dismissed", "reason": "not_qualified"}); status != http.StatusOK {
		t.Fatalf("dismiss with a legacy reason: status %d, want 200", status)
	}
	var stored string
	d.QueryRow(`SELECT reason FROM decision WHERE vacancy=?`, id).Scan(&stored)
	if stored != "not_qualified" || statusOf(t, ts, id) != "Dismissed — I don't qualify" {
		t.Errorf("stored reason %q, status %q, want not_qualified and \"Dismissed — I don't qualify\"", stored, statusOf(t, ts, id))
	}
	old := add(t, cat, post("https://example.com/jobs/nfm2", "Role", "Co"))
	decide(t, d, old, "dismissed", "not_qualified")
	if got := statusOf(t, newServer(t, d, serverOpts{dismissReasons: true}), old); got != "Dismissed — I don't qualify" {
		t.Errorf("old row with the flag on reads %q, want \"Dismissed — I don't qualify\"", got)
	}
}

func markCodes(action map[string]any) []string {
	var out []string
	marks, _ := action["marks"].([]any)
	for _, m := range marks {
		out = append(out, m.(map[string]any)["code"].(string))
	}
	return out
}

func TestDismissMarksListPerStage(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d, serverOpts{dismissReasons: true})
	inboxID := add(t, newCat(d), post("https://example.com/jobs/marks-inbox", "Role", "Co"))
	shortID := add(t, newCat(d), post("https://example.com/jobs/marks-short", "Role", "Co"))
	decide(t, d, shortID, "shortlist", "")
	for _, c := range []struct {
		name string
		id   int64
		want string
	}{
		{"Inbox", inboxID, "title seniority requirements terms company not_found"},
		{"Shortlist", shortID, "title seniority requirements terms company closed not_found"},
	} {
		if got := strings.Join(markCodes(dismissAction(t, ts, c.id)), " "); got != c.want {
			t.Errorf("%s marks = %q, want %q", c.name, got, c.want)
		}
	}
}

type markCase struct {
	name, title, goals, me string
	facts                  []facts.Fact
	weights                map[string]float64
	check                  []shortlistcheck.Answer
	code, why, whyTile     string
}

func tileLine(t *testing.T, ts *httptest.Server, id int64, name string) string {
	t.Helper()
	b, _ := apiGetRaw(t, ts, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
	for _, tile := range b["band"].(map[string]any)["tiles"].([]any) {
		if m := tile.(map[string]any); m["name"] == name {
			return m["line"].(string)
		}
	}
	t.Fatalf("no %s tile", name)
	return ""
}

func TestDismissMarkWhys(t *testing.T) {
	money := facts.Fact{Kind: facts.Money, Value: `{"max":50000,"currency":"EUR","period":"year"}`, Source: facts.Source{Way: facts.Vocabulary}}
	zone := facts.Fact{Kind: facts.TimeZone, Value: "PST", Source: facts.Source{Way: facts.Vocabulary}}
	pay := `"compensation":{"cashMin":100000,"currency":"EUR","period":"year"}`
	texts := []string{"Zephyr SDK experience", "Quorvane framework knowledge", "Brakkit systems background", "Vellum pipeline operations", "Orrery scheduling tooling"}
	lines := []facts.Fact{}
	for _, text := range texts {
		lines = append(lines, facts.Fact{Kind: facts.Requirement, Value: text, Flag: facts.Required, Source: facts.Source{Way: facts.Vocabulary}})
	}
	confirmed := func(have map[int]bool) string {
		var parts []string
		for _, i := range slices.Sorted(maps.Keys(have)) {
			parts = append(parts, fmt.Sprintf(`{"text":%q,"have":%t}`, texts[i], have[i]))
		}
		return `{"skills":[{"name":"Go","level":"Proficient"}],"languages":[{"name":"English","level":"native"}],"confirmedFacts":[` + strings.Join(parts, ",") + `]}`
	}
	oneMetTwoNot := confirmed(map[int]bool{0: true, 3: false, 4: false})
	allMet := confirmed(map[int]bool{0: true, 1: true, 2: true, 3: true, 4: true})
	answers := []shortlistcheck.Answer{}
	for _, text := range texts[1:3] {
		answers = append(answers, shortlistcheck.Answer{Requirement: text, Verdict: "✓", Reason: "Because.", Excerpt: "text"})
	}
	cases := []markCase{
		{name: "Title far from the target roles", title: "Staff Engineer", goals: `{"name":"P","targetRoles":["Gardener"]}`, code: "title", why: "Far from your target roles."},
		{name: "Money below the minimum", title: "Role", goals: `{"name":"P",` + pay + `}`, facts: []facts.Fact{money}, code: "terms", whyTile: "Money"},
		{name: "Time zone weighs more than Money", title: "Role", goals: `{"name":"P",` + pay + `,"timeZones":["europe_africa"]}`, facts: []facts.Fact{money, zone},
			weights: map[string]float64{"money": 1, "time_zone": 3}, code: "terms", whyTile: "Time zone"},
		{name: "Money weighs more than Time zone", title: "Role", goals: `{"name":"P",` + pay + `,"timeZones":["europe_africa"]}`, facts: []facts.Fact{money, zone},
			weights: map[string]float64{"money": 3, "time_zone": 1}, code: "terms", whyTile: "Money"},
		{name: "Experience short of the years asked", title: "Role", goals: `{"name":"P"}`, me: `{"experience":[{"company":"A","title":"Engineer","start":"2023-01","end":"2024-01"}]}`,
			facts: []facts.Fact{{Kind: facts.Years, Value: "10", Source: facts.Source{Way: facts.Vocabulary}}}, code: "seniority", whyTile: "Experience"},
		{name: "Requirements with a current Shortlist check", title: "Role", goals: `{"name":"P"}`, me: oneMetTwoNot, facts: lines, check: answers, code: "requirements", why: "3 of 5 requirements met"},
		{name: "Requirements counting a skill line", title: "Role", goals: `{"name":"P"}`, me: oneMetTwoNot,
			facts: append(slices.Clone(lines), facts.Fact{Kind: facts.Requirement, Value: "Go", Flag: facts.Preferred, Source: facts.Source{Way: facts.Vocabulary}}), check: answers, code: "requirements", why: "4 of 6 requirements met"},
		{name: "Requirements without a current check", title: "Role", goals: `{"name":"P"}`, me: oneMetTwoNot, facts: lines, code: "requirements", why: "Requirements score 33"},
		{name: "Requirements marked by a language alone", title: "Role", goals: `{"name":"P"}`, me: allMet,
			facts: append(slices.Clone(lines), facts.Fact{Kind: facts.Language, Value: "Mandarin", Flag: facts.Required, Source: facts.Source{Way: facts.Vocabulary}}), code: "requirements", whyTile: "Languages"},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := openTestDB(t)
			if _, err := d.Exec(`UPDATE profile SET data=? WHERE id=1`, c.goals); err != nil {
				t.Fatal(err)
			}
			if c.me != "" {
				if _, err := d.Exec(`INSERT INTO me (account, data) VALUES (1, ?)`, c.me); err != nil {
					t.Fatal(err)
				}
			}
			id := add(t, newCat(d), post(fmt.Sprintf("https://example.com/jobs/why%d", i), c.title, "Acme"))
			seeded := append(slices.Clone(c.facts), facts.Fact{Kind: facts.Analysed, Value: "seed", Source: facts.Source{Way: facts.Vocabulary}})
			if err := facts.Save(context.Background(), d, id, 1, "seed", seeded); err != nil {
				t.Fatal(err)
			}
			if c.check != nil {
				decide(t, d, id, "shortlist", "")
				version, _, err := catalog.VacancyVersion(context.Background(), d, id)
				var digest string
				if err == nil {
					digest, err = shortlistcheck.Digest(context.Background(), d, 1, id, version)
				}
				if err == nil {
					err = shortlistcheck.Save(context.Background(), d, 1, id, digest, shortlistcheck.Check{Answers: c.check}, testNow)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			rules := func() fit.Rules { return fit.Rules{Weights: c.weights, Rates: defaultRules().Rates} }
			if c.weights == nil {
				rules = defaultRules
			}
			ts := newServer(t, d, serverOpts{dismissReasons: true, rules: rules})
			marks, _ := dismissAction(t, ts, id)["marks"].([]any)
			var got map[string]any
			for _, m := range marks {
				if m.(map[string]any)["code"] == c.code {
					got = m.(map[string]any)
				}
			}
			want := c.why
			if c.whyTile != "" {
				want = tileLine(t, ts, id, c.whyTile)
			}
			if got == nil || got["marked"] != true || got["why"] != want || want == "" {
				t.Fatalf("mark %s = %v, want marked with why %q", c.code, got, want)
			}
			if title, _ := got["why"].(string); c.code == "title" && strings.Contains(title, c.title) {
				t.Errorf("title why %q contains the vacancy title", title)
			}
		})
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
