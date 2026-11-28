package main

import "testing"

func TestVacancyPageKeepsAStatedWorkAuthorizationUnderTheDefaultSettings(t *testing.T) {
	base, ids := serveWithVacancies(t,
		`{"name":"Tester","targetRoles":["Engineer"]}`,
		`{"workAuthorizations":[{"country":"US","status":"need_visa"}]}`,
		[]mustVacancy{{"Platform Engineer", "<p>Remote, US-based</p>"}})

	var value, verdict string
	tiles, _ := bandOf(t, base, ids[0])["tiles"].([]any)
	for _, raw := range tiles {
		if tile, _ := raw.(map[string]any); tile["name"] == "Work authorization" {
			value, verdict = tile["value"].(string), tile["verdict"].(string)
		}
	}
	if value != "US" || verdict != "✕" {
		t.Errorf("Work authorization tile: value %q, verdict %q; want it present as US with ✕", value, verdict)
	}
}
