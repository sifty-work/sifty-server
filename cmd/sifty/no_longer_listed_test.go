package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/runner"
)

func boardJSON(company string, jobs ...string) fetchtest.MapEntry {
	return fetchtest.MapEntry{Response: fetch.Response{Status: 200, Body: []byte(`{"company":{"name":"` + company + `"},"jobs":[` + strings.Join(jobs, ",") + `]}`)}}
}

func boardJob(board string, id int, title string) string {
	return fmt.Sprintf(`{"id":%d,"title":%q,"absolute_url":"https://boards.greenhouse.io/%s/jobs/%d","content":"Build things."}`, id, title, board, id)
}

func feedXML(items ...string) fetchtest.MapEntry {
	return fetchtest.MapEntry{Response: fetch.Response{Status: 200, ContentType: "application/rss+xml", Body: []byte(`<rss><channel>` + strings.Join(items, "") + `</channel></rss>`)}}
}

func feedItem(id, title, company string) string {
	return fmt.Sprintf(`<item><title>%s</title><link>https://feeds.example.com/jobs/%s</link><company>%s</company><description>Write things.</description></item>`, title, id, company)
}

func TestAVacancyItsWholeListSourceDroppedIsMarkedUntilItReturns(t *testing.T) {
	const acme, orbit, feed = "https://boards-api.greenhouse.io/v1/boards/acme/jobs?content=true", "https://boards-api.greenhouse.io/v1/boards/orbit/jobs?content=true", "https://feeds.example.com/jobs.xml"
	a, b, f := boardJob("acme", 1, "Backend Engineer"), boardJob("acme", 2, "Data Analyst"), boardJob("acme", 3, "Site Reliability Engineer")
	site := fetchtest.NewMap()
	site.Set(acme, boardJSON("Acme", a, b, f))
	site.Set(orbit, boardJSON("Orbit", boardJob("orbit", 5, "Product Designer")))
	site.Set(feed, feedXML(feedItem("c", "Technical Writer", "Quill"), feedItem("f", "Site Reliability Engineer", "Acme")))

	settings := filepath.Join(t.TempDir(), "sifty.yaml")
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC).Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	d := openTestDB(t)
	r := runner.New(d, nil, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	src := registerKindsOn(t, r, d, func(*db.DB, *config.Store) modelSource { return fixedModel{nil} }, settings, newCatalog(d, now), now, site)
	store, _, err := config.Open(settings)
	if err != nil {
		t.Fatal(err)
	}
	col := collect.New(store, newCatalog(d, now), r, site, d, false, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	col.Register()
	base := newRouteServerCollecting(t, d, r, src, col)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Start(ctx)
	insertProfile(t, d, 1, "Backend Engineer", "Data Analyst", "Site Reliability Engineer", "Product Designer", "Technical Writer", "Support Lead")
	for _, address := range []string{"https://boards.greenhouse.io/acme", "https://boards.greenhouse.io/orbit", feed} {
		if out, status := apiSend(t, "POST", base, "/api/sources", map[string]any{"url": address}); status != 200 {
			t.Fatalf("adding %s as a source of the signed-in account = %d %v, want 200", address, status, out)
		}
	}

	collectOnce := func() {
		clock.Add(3 * 3600)
		id, err := r.Enqueue(runner.Spec{Kind: "collect"})
		if err != nil {
			t.Fatal(err)
		}
		waitFor(t, 5*time.Second, func() bool {
			var state string
			d.QueryRow(`SELECT state FROM job WHERE id=?`, id).Scan(&state)
			return state == "done"
		})
	}
	unlisted := func() string {
		out, _ := apiGet(t, base, "/api/vacancies?includeUnlisted=true")
		var marked []string
		rows := out["rows"].([]any)
		if out["counts"].(map[string]any)["inbox"] != float64(len(rows)) {
			t.Fatalf("counts.inbox = %v with includeUnlisted, want the %d rows", out["counts"], len(rows))
		}
		if len(rows) < 5 {
			t.Fatalf("the list holds %d vacancies, want at least 5", len(rows))
		}
		for _, row := range rows {
			if row.(map[string]any)["unlisted"] == true {
				marked = append(marked, row.(map[string]any)["title"].(string))
			}
		}
		return strings.Join(marked, ",")
	}
	collectOnce()
	if got := unlisted(); got != "" {
		t.Fatalf("unlisted after the first run = %q, want none", got)
	}

	site.Set(acme, boardJSON("Acme", a))
	site.Set(orbit, fetchtest.MapEntry{Err: fetch.ErrNotFound})
	site.Set(feed, feedXML(feedItem("d", "Support Lead", "Quill"), feedItem("f", "Site Reliability Engineer", "Acme")))
	collectOnce()
	if got := unlisted(); got != "" {
		t.Errorf("unlisted after one run without the vacancy = %q, want none", got)
	}
	collectOnce()
	if got := unlisted(); got != "Data Analyst" {
		t.Errorf("unlisted after two runs = %q, want only the vacancy its board dropped", got)
	}
	shown, _ := apiGet(t, base, "/api/vacancies")
	var titles []string
	for _, row := range shown["rows"].([]any) {
		titles = append(titles, row.(map[string]any)["title"].(string))
	}
	if all := strings.Join(titles, ","); strings.Contains(all, "Data Analyst") || !strings.Contains(all, "Site Reliability Engineer") || shown["counts"].(map[string]any)["inbox"] != float64(len(titles)) {
		t.Errorf("the list without includeUnlisted = %v with counts %v, want every vacancy but Data Analyst", titles, shown["counts"])
	}
	var id int64
	d.QueryRow(`SELECT id FROM vacancy WHERE title='Data Analyst'`).Scan(&id)
	if view, _ := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d", id)); view["unlisted"] != true {
		t.Errorf("the vacancy view = %v, want unlisted", view)
	}

	site.Set(acme, boardJSON("Acme", a, b, f))
	collectOnce()
	if got := unlisted(); got != "" {
		t.Errorf("unlisted after the board lists the vacancy again = %q, want none", got)
	}
}
