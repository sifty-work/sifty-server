package main

import (
	"fmt"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/runner"
)

func requirementVerdict(t *testing.T, base string, vacancy int64, text string) string {
	t.Helper()
	view, status := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d?profile=1", vacancy))
	band, _ := view["band"].(map[string]any)
	if status != http.StatusOK || band == nil {
		t.Fatalf("GET vacancy: status %d: %v", status, view)
	}
	groups, _ := band["groups"].([]any)
	for _, g := range groups {
		items, _ := g.(map[string]any)["items"].([]any)
		for _, raw := range items {
			if it := raw.(map[string]any); it["text"] == text {
				return it["verdict"].(string)
			}
		}
	}
	t.Fatalf("requirement %q not on the vacancy page: %v", text, band["groups"])
	return ""
}

func TestEditedFactWordingKeepsTheRequirementDecided(t *testing.T) {
	d := openTestDB(t)
	base := newRouteServer(t, d, runner.New(d, nil, time.Now, slog.Default()))
	vacancy := insertFullVacancy(t, d, "https://jobs.example.com/facts-1", "Backend Engineer", "Stackworks")
	seedFacts(t, d, vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	if _, status := apiSend(t, http.MethodPatch, base, "/api/me", map[string]any{"confirmedFacts": []map[string]any{{"text": "Fluent German", "have": true}}}); status != http.StatusOK {
		t.Fatalf("PATCH me: status %d", status)
	}
	if got := requirementVerdict(t, base, vacancy, "Fluent German"); got != "✓" {
		t.Fatalf("verdict before the edit = %q, want ✓", got)
	}

	edited := []map[string]any{{"text": "Fluent German", "have": true, "wording": "I speak German at C1"}}
	if _, status := apiSend(t, http.MethodPatch, base, "/api/me", map[string]any{"confirmedFacts": edited}); status != http.StatusOK {
		t.Fatalf("PATCH me with wording: status %d", status)
	}
	if got := requirementVerdict(t, base, vacancy, "Fluent German"); got != "✓" {
		t.Errorf("verdict after editing the wording = %q, want ✓: the requirement is matched on the original text", got)
	}
}
