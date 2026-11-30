package inbox_test

import (
	"fmt"
	"testing"
	"time"
)

func TestProfileReachCountEqualsWhatTheInboxShowsForTheTermAlone(t *testing.T) {
	d := openTestDB(t)
	cat := newCat(d)
	add(t, cat, postWithText("https://example.com/jobs/r1", "Senior Engineers", "Acme", "build things"))
	add(t, cat, postWithText("https://example.com/jobs/r2", "Platform Lead", "Acme", "an engineer who writes golang services"))
	tagged := postWithText("https://example.com/jobs/r3", "Golang Dev", "Acme", "systems")
	tagged.Tags = []string{"remote"}
	add(t, cat, tagged)
	expired := postWithText("https://example.com/jobs/r4", "Expired Engineer", "Acme", "golang remote")
	expired.Expires = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	add(t, cat, expired)
	add(t, cat, postWithText("https://example.com/jobs/r5", "Restricted Engineer", "Acme", "golang"))
	add(t, cat, postWithText("https://example.com/jobs/r6", "Banned Engineer", "Acme", "golang remote"))
	for _, e := range []struct {
		word    string
		profile int
	}{{"restricted", 1}, {"banned", 0}} {
		d.Exec(`INSERT INTO exclusion (account,kind,value,norm,profile_id,created) VALUES (1,'word',?,?,?,'2026-01-01T00:00:00Z')`,
			e.word, e.word, e.profile)
	}
	ts := newTestServer(t, d)

	for _, profile := range []int{1, 2} {
		full := profileData{Name: "Profile", Roles: []string{"engineer"}, Keywords: []string{"golang"}, AllOf: []string{"remote"}}
		writeProfile(t, d, profile, full)
		reach := apiGet(t, ts, fmt.Sprintf("/api/profiles/%d/reach", profile))
		for _, tc := range []struct {
			group string
			alone profileData
		}{
			{"roles", profileData{Name: "Profile", Roles: full.Roles}},
			{"keywords", profileData{Name: "Profile", Keywords: full.Keywords}},
			{"allOf", profileData{Name: "Profile", Keywords: full.AllOf}},
		} {
			rows, _ := reach[tc.group].([]any)
			if len(rows) != 1 {
				t.Fatalf("profile %d %s: got %d terms, want 1", profile, tc.group, len(rows))
			}
			got, _ := rows[0].(map[string]any)["count"].(float64)
			writeProfile(t, d, profile, tc.alone)
			want := countOf(apiGet(t, ts, fmt.Sprintf("/api/vacancies?profile=%d", profile)), "inbox")
			if got != want {
				t.Errorf("profile %d %s: reach %v, inbox with the term alone %v", profile, tc.group, got, want)
			}
		}
	}
}
