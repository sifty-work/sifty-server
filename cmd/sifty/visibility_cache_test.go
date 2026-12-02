package main

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
)

func TestTheListAndTheCountsFollowAChangedProfileOrCatalogueAtOnce(t *testing.T) {
	dir := t.TempDir()
	seed, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	addHarnessAccount(t, seed)
	insertProfile(t, seed, 1, "engineer")
	first := insertFullVacancy(t, seed, "https://example.com/jobs/1", "Platform Engineer", "Acme")
	post := listing.Posting{URL: "https://example.com/jobs/2", Title: "Brand Designer", Company: "Bolt", Text: "<p>Join our studio.</p>", TextState: listing.TextFull}
	designer, _, err := catalog.New(seed, time.Now).Upsert(context.Background(), post, "src")
	if err != nil {
		t.Fatal(err)
	}
	seed.Close()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	listed := func() string {
		out, _ := apiGet(t, base, "/api/vacancies?profile=1&stage=inbox")
		var titles []string
		for _, r := range out["rows"].([]any) {
			titles = append(titles, r.(map[string]any)["title"].(string))
		}
		slices.Sort(titles)
		return fmt.Sprint(titles)
	}
	decide := func(id int64, to string) float64 {
		out, status := apiSend(t, "POST", base, fmt.Sprintf("/api/vacancies/%d/decision", id), map[string]any{"profile": 1, "from": "inbox", "to": to})
		if status != 200 {
			t.Fatalf("decision on %d: status %d", id, status)
		}
		return out["counts"].(map[string]any)["inbox"].(float64)
	}
	if got := listed(); got != "[Platform Engineer]" {
		t.Fatalf("list for the engineer role = %s, want only the engineer vacancy", got)
	}
	insertFullVacancy(t, d, "https://example.com/jobs/3", "Backend Engineer", "Cobalt")
	if got := listed(); got != "[Backend Engineer Platform Engineer]" {
		t.Fatalf("list after a new engineer vacancy = %s, want both engineer vacancies", got)
	}
	post.Title = "Design Engineer"
	if id, outcome, err := catalog.New(d, time.Now).Upsert(context.Background(), post, "src"); err != nil || id != designer || outcome != catalog.OutcomeUnchanged {
		t.Fatalf("collected title change: id %d (want %d), outcome %v, error %v, want the same vacancy unchanged", id, designer, outcome, err)
	}
	if got := listed(); got != "[Backend Engineer Design Engineer Platform Engineer]" {
		t.Fatalf("list after an old vacancy's title became an engineer title = %s, want it listed at once", got)
	}
	if got := decide(first, "dismissed"); got != 2 {
		t.Errorf("Inbox count after a decision = %v, want 2: the new and the retitled engineer vacancies counted", got)
	}
	if _, status := apiSend(t, "PATCH", base, "/api/profiles/1", map[string]any{"targetRoles": []string{"design"}}); status != 200 {
		t.Fatalf("change the role: status %d", status)
	}
	if got := listed(); got != "[Design Engineer]" {
		t.Errorf("list after the role changed to design = %s, want only the retitled vacancy", got)
	}
	if got := decide(designer, "shortlist"); got != 0 {
		t.Errorf("Inbox count after the role changed = %v, want 0: the engineers no longer visible", got)
	}
}
