package main

import (
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

const reSearchMigration = "066_search_again_for_wikidata.sql"

func TestStartupReSearchRunsOnceAfterMigration(t *testing.T) {
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	before := fstest.MapFS{}
	for _, name := range names {
		if name < reSearchMigration {
			data, err := fs.ReadFile(db.Migrations, name)
			if err != nil {
				t.Fatal(err)
			}
			before[name] = &fstest.MapFile{Data: data}
		}
	}
	path := filepath.Join(t.TempDir(), "test.db")
	seed, err := db.Open(path, before)
	if err != nil {
		t.Fatal(err)
	}
	addHarnessAccount(t, seed)
	insertProfile(t, seed, 1, "Backend Engineer")
	vacancy := func(n int) int64 {
		return insertFullVacancy(t, seed, fmt.Sprintf("https://jobs.boardsample.example/view/%d", n), "Backend Engineer", fmt.Sprintf("Company %d", n))
	}
	nothing, withPage, withAddress, pending, unlisted := vacancy(1), vacancy(2), vacancy(3), vacancy(4), vacancy(5)
	viaWikidata := insertFullVacancy(t, seed, "https://jobs.boardsample.example/view/6", "Backend Engineer", "Quillbrook")
	stamp := time.Now().UTC().Format(time.RFC3339)
	for _, v := range []struct {
		id                  int64
		url, email          string
		typed, manual, rows int
	}{
		{nothing, "", "", 0, 0, 1}, {withPage, "https://boards.greenhouse.io/company2/jobs/1", "", 0, 0, 1},
		{withAddress, "", "jobs@company3.example", 1, 0, 1}, {pending, "", "", 0, 1, 1}, {unlisted, "", "", 0, 0, 1}, {viaWikidata, "", "", 0, 0, 1},
	} {
		seed.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'shortlist', '', ?)`, v.id, stamp)
		seed.Exec(`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, typed, manual) VALUES (?, ?, '', '', ?, ?, ?, ?)`, v.id, v.url, stamp, v.email, v.typed, v.manual)
		seed.Exec(`INSERT INTO job (kind, subject, state, not_before, created, updated) VALUES ('locate', ?, 'done', ?, ?, ?)`, fmt.Sprint(v.id), stamp, stamp, stamp)
	}
	seed.Exec(`INSERT INTO job (kind, subject, state, not_before, created, updated) VALUES ('shortlist_check', ?, 'done', ?, ?, ?)`, fmt.Sprint(nothing), stamp, stamp, stamp)
	seed.Exec(`UPDATE vacancy_source SET missed=2 WHERE vacancy_id=?`, unlisted)
	kept := func(d *db.DB) string {
		var out []string
		rows, err := d.Query(`SELECT 'page', vacancy, url, email, typed, manual FROM employer_page WHERE vacancy IN (?, ?, ?)
			UNION ALL SELECT kind, id, subject, state, 0, 0 FROM job WHERE (kind='locate' AND subject IN (?, ?, ?)) OR kind='shortlist_check' ORDER BY 1, 2`,
			withPage, withAddress, pending, withPage, withAddress, pending)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var a, c, e string
			var b, f, g int64
			rows.Scan(&a, &b, &c, &e, &f, &g)
			out = append(out, fmt.Sprint(a, b, c, e, f, g))
		}
		return strings.Join(out, "\n")
	}
	want := kept(seed)
	if err := seed.Close(); err != nil {
		t.Fatal(err)
	}

	d, err := db.Open(path, db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	stub := &searchStub{next: http.DefaultTransport}
	http.DefaultTransport = stub
	t.Cleanup(func() { http.DefaultTransport = stub.next })
	settings := filepath.Join(t.TempDir(), "sifty.yaml")
	if err := os.WriteFile(settings, []byte("web_search: tavily\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, _, err := config.Open(settings)
	if err != nil {
		t.Fatal(err)
	}
	model := &models.FakeModel{}
	web := fetchtest.NewMap()
	wikidata := func(query string, body string) {
		web.Set("https://www.wikidata.org/w/api.php?"+query, fetchtest.MapEntry{Response: fetch.Response{Status: 200, Body: []byte(body)}})
	}
	wikidata("action=wbsearchentities&format=json&language=en&limit=5&maxlag=5&search=Company+1&type=item", `{"search":[]}`)
	wikidata("action=wbsearchentities&format=json&language=en&limit=5&maxlag=5&search=Quillbrook&type=item", `{"search":[{"id":"Q1","match":{"text":"Quillbrook"}}]}`)
	wikidata("action=wbgetentities&format=json&ids=Q1&maxlag=5&props=claims", `{"entities":{"Q1":{"claims":{"P856":[{"mainsnak":{"datavalue":{"value":"https://quillbrook.com"}}}]}}}}`)
	web.Set("https://quillbrook.com/", fetchtest.MapEntry{Response: fetch.Response{URL: "https://quillbrook.com/", Status: 200, Body: []byte(`<a href="https://boards.greenhouse.io/quillbrook/jobs/77">Backend Engineer</a>`)}})
	wikidataRequests := func() (n int) {
		for _, u := range web.Requests() {
			if strings.HasPrefix(u, "https://www.wikidata.org/") {
				n++
			}
		}
		return n
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := runner.New(d, nil, time.Now, logger)
	search := websearch.New(store, func(string) string { return "invented-search-key" }, false, slog.Default())
	registerJobKinds(r, d, store, fixedModel{model}, catalog.New(d, time.Now), web, logger, false, time.Now, formread.NewReader(web, formread.Embedded()), search, t.TempDir(), t.TempDir())
	go r.Start(t.Context())

	locateJobs := func(id int64) (n int) {
		d.QueryRow(`SELECT count(*) FROM job WHERE kind='locate' AND subject IN (?, ?)`, fmt.Sprint(id), runner.JobSubject(harnessID, id)).Scan(&n)
		return n
	}
	queueUnsearched(t.Context(), d, r, logger)
	waitFor(t, 5*time.Second, func() bool {
		var n int
		d.QueryRow(`SELECT count(*) FROM job WHERE kind='locate' AND subject=? AND state='done'`, runner.JobSubject(harnessID, nothing)).Scan(&n)
		return n == 1
	})
	waitFor(t, 5*time.Second, func() bool {
		var n int
		d.QueryRow(`SELECT count(*) FROM employer_page WHERE vacancy=? AND way='wikidata'`, viaWikidata).Scan(&n)
		return n == 1
	})
	var url string
	d.QueryRow(`SELECT url FROM employer_page WHERE vacancy=?`, viaWikidata).Scan(&url)
	if url != "https://boards.greenhouse.io/quillbrook/jobs/77" {
		t.Errorf("the page only step 2b finds = %q, want the Greenhouse job on the company's site", url)
	}
	firstStart := wikidataRequests()
	var searchedAt int
	d.QueryRow(`SELECT count(*) FROM employer_page WHERE vacancy=? AND url='' AND email=''`, nothing).Scan(&searchedAt)
	if searchedAt != 1 || locateJobs(unlisted) != 0 {
		t.Errorf("after the first start: found-nothing vacancy has %d new rows, unlisted vacancy has %d locate jobs, want its search done once and none for the unlisted one", searchedAt, locateJobs(unlisted))
	}
	if got := kept(d); got != want {
		t.Errorf("after the first start the rows of the vacancies with a page, an address and a pending search are\n%s\nwant them unchanged\n%s", got, want)
	}
	var otherKind int
	d.QueryRow(`SELECT count(*) FROM job WHERE kind='shortlist_check' AND subject=?`, fmt.Sprint(nothing)).Scan(&otherKind)
	if otherKind != 1 {
		t.Errorf("finished jobs of another kind on the found-nothing vacancy = %d, want it kept", otherKind)
	}
	if asked := stub.asked(); len(asked) != 0 || len(model.Calls()) != 0 {
		t.Errorf("web searches %q and %d model calls at start-up, want none", asked, len(model.Calls()))
	}

	queueUnsearched(t.Context(), d, r, logger)
	if got := wikidataRequests(); got != firstStart {
		t.Errorf("Wikidata requests after the second start = %d, want the %d of the first", got, firstStart)
	}
	if n := locateJobs(nothing); n != 1 || locateJobs(withPage)+locateJobs(withAddress)+locateJobs(pending) != 3 {
		t.Errorf("after the second start the found-nothing vacancy has %d locate jobs, want its one earlier search and no new one", n)
	}
}
