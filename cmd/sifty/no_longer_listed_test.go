package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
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
	sources := fmt.Sprintf("sources:\n  - {url: https://boards.greenhouse.io/acme}\n  - {url: https://boards.greenhouse.io/orbit}\n  - {url: %s}\n", feed)
	if err := os.WriteFile(settings, []byte(sources), 0600); err != nil {
		t.Fatal(err)
	}
	var clock atomic.Int64
	clock.Store(time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC).Unix())
	now := func() time.Time { return time.Unix(clock.Load(), 0).UTC() }
	d := openTestDB(t)
	r := runner.New(d, nil, now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	src := registerKindsOn(t, r, d, func(*db.DB, *config.Store) modelSource { return fixedModel{nil} }, settings, catalog.New(d, now), now, site)
	store, _, err := config.Open(settings)
	if err != nil {
		t.Fatal(err)
	}
	collect.New(store, catalog.New(d, now), r, site, d, false, now, slog.New(slog.NewTextHandler(io.Discard, nil))).Register()
	base := newRouteServerOn(t, d, r, candidate.Readers{}, nil, src)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Start(ctx)
	insertProfile(t, d, 1, "Backend Engineer", "Data Analyst", "Site Reliability Engineer", "Product Designer", "Technical Writer", "Support Lead")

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

func TestAnUnlistedVacancyIsHiddenOutsideTheArchiveAndCannotBeSelected(t *testing.T) {
	d := openTestDB(t)
	r := runner.New(d, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	base := newRouteServer(t, d, r)
	insertProfile(t, d, 1, "Backend Engineer")
	u1 := insertFullVacancy(t, d, "https://example.com/jobs/2", "Backend Engineer", "Globex")
	u2 := insertFullVacancy(t, d, "https://example.com/jobs/3", "Backend Engineer", "Initech")
	u3 := insertFullVacancy(t, d, "https://example.com/jobs/4", "Backend Engineer", "Hooli")
	d.Exec(`UPDATE vacancy_source SET missed=2`)
	d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'shortlist', '', '2026-01-01T00:00:00Z'), (1, ?, 'dismissed', '', '2026-01-01T00:00:00Z')`, u2, u3)
	held := func(stage, query string) (int, float64) {
		out, _ := apiGet(t, base, "/api/vacancies?stage="+stage+query)
		return len(out["rows"].([]any)), out["counts"].(map[string]any)[stage].(float64)
	}
	if rows, n := held("shortlist", ""); rows != 0 || n != 0 {
		t.Errorf("Shortlist without includeUnlisted: %d rows, count %v, want none", rows, n)
	}
	if rows, n := held("shortlist", "&includeUnlisted=true"); rows != 1 || n != 1 {
		t.Errorf("Shortlist with includeUnlisted: %d rows, count %v, want the unlisted vacancy", rows, n)
	}
	if rows, n := held("dismissed", ""); rows != 1 || n != 1 {
		t.Errorf("Dismissed: %d rows, count %v, want the unlisted vacancy it holds", rows, n)
	}
	var jobs, jobsAfter, decided int
	d.QueryRow(`SELECT COUNT(*) FROM job`).Scan(&jobs)
	out, status := apiSend(t, "POST", base, fmt.Sprintf("/api/vacancies/%d/decision", u1), map[string]any{"from": "inbox", "to": "shortlist"})
	d.QueryRow(`SELECT COUNT(*) FROM job`).Scan(&jobsAfter)
	d.QueryRow(`SELECT COUNT(*) FROM decision WHERE vacancy=?`, u1).Scan(&decided)
	if status != 409 || !strings.Contains(fmt.Sprint(out), "no longer on the site") || decided != 0 || jobsAfter != jobs {
		t.Errorf("selecting an unlisted vacancy: %d %v, decisions %d, jobs %d to %d, want 409, nothing decided, nothing queued", status, out, decided, jobs, jobsAfter)
	}
	u4 := insertFullVacancy(t, d, "https://example.com/jobs/5", "Backend Engineer", "Umbrella")
	d.Exec(`UPDATE vacancy_source SET missed=2 WHERE vacancy_id=?`, u4)
	d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'applied', '', '2026-01-01T00:00:00Z')`, u4)
	_, status = apiSend(t, "POST", base, fmt.Sprintf("/api/vacancies/%d/decision", u4), map[string]any{"from": "applied", "to": "shortlist"})
	d.QueryRow(`SELECT COUNT(*) FROM job`).Scan(&jobsAfter)
	apiGet(t, base, fmt.Sprintf("/api/vacancies/%d", u4))
	queueUnsearched(t.Context(), d, r, slog.New(slog.NewTextHandler(io.Discard, nil)))
	var stage string
	d.QueryRow(`SELECT COUNT(*) - ?, (SELECT stage FROM decision WHERE vacancy=?) FROM job`, jobsAfter, u4).Scan(&decided, &stage)
	if status != 200 || stage != "shortlist" || jobsAfter != jobs || decided != 0 {
		t.Errorf("undoing an application of an unlisted vacancy: %d, stage %q, jobs %d to %d, then %d more after its page and the start-up search, want 200 into Shortlist with nothing queued", status, stage, jobs, jobsAfter, decided)
	}
	u5 := insertFullVacancy(t, d, "https://example.com/jobs/6", "Backend Engineer", "Soylent")
	d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'shortlist', '', '2026-01-01T00:00:00Z')`, u5)
	var searches int
	var subject string
	locateJobs := func() {
		d.QueryRow(`SELECT COUNT(*), COALESCE(MAX(subject), '') FROM job WHERE kind='locate'`).Scan(&searches, &subject)
	}
	if locateJobs(); searches != 0 {
		t.Fatalf("employer page searches before the start-up search = %d, want none", searches)
	}
	queueUnsearched(t.Context(), d, r, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if locateJobs(); searches != 1 || subject != runner.JobSubject(harnessID, u5) {
		t.Errorf("employer page searches after the start-up search = %d for %q, want one for the listed Shortlist vacancy %d and none for the unlisted ones", searches, subject, u5)
	}
}
