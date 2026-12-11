package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

const (
	tavilyHost     = "api.tavily.com"
	firecrawlHost  = "api.firecrawl.dev"
	langsearchHost = "api.langsearch.com"
)

const allProviders = "web_search: [tavily, firecrawl, langsearch]\n"

func sharedKeys(env string) string { return "invented-" + env }

func fixedSource(*db.DB, *config.Store) modelSource { return fixedModel{&models.FakeModel{}} }

type searchAnswer struct {
	status  int
	results [][2]string
}

type searchStub struct {
	next    http.RoundTripper
	answers map[string]searchAnswer
	answer  func(host, query string) searchAnswer
	mu      sync.Mutex
	queries []string
	keys    []string
}

func (s *searchStub) RoundTrip(req *http.Request) (*http.Response, error) {
	if host := req.URL.Hostname(); host == "127.0.0.1" || host == "localhost" {
		return s.next.RoundTrip(req)
	}
	host := req.URL.Host
	if host != tavilyHost && host != firecrawlHost && host != langsearchHost {
		return nil, fmt.Errorf("no network in tests: %s", host)
	}
	var ask struct{ Query string }
	json.NewDecoder(req.Body).Decode(&ask)
	s.mu.Lock()
	s.queries = append(s.queries, host+" "+ask.Query)
	s.keys = append(s.keys, host+" "+req.Header.Get("Authorization"))
	s.mu.Unlock()
	var a searchAnswer
	if s.answer != nil {
		a = s.answer(host, ask.Query)
	} else if host == tavilyHost {
		s.mu.Lock()
		a = s.answers[ask.Query]
		s.mu.Unlock()
	}
	if a.status == 0 {
		a.status = http.StatusOK
	}
	items := make([]string, len(a.results))
	for i, r := range a.results {
		items[i] = fmt.Sprintf(`{"title":%q,"name":%q,"url":%q}`, r[0], r[0], r[1])
	}
	list := "[" + strings.Join(items, ",") + "]"
	body := map[string]string{
		tavilyHost:     `{"results":` + list + `}`,
		firecrawlHost:  `{"data":{"web":` + list + `}}`,
		langsearchHost: `{"code":200,"data":{"webPages":{"value":` + list + `}}}`,
	}[host]
	return &http.Response{StatusCode: a.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

func (s *searchStub) asked() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.queries...)
}

func newWebFix(t *testing.T, provider string, answers map[string]searchAnswer) (locateFix, *searchStub) {
	t.Helper()
	return newWebFixOn(t, "web_search: "+provider+"\n", answers, func(*db.DB, *config.Store) modelSource { return fixedModel{&models.FakeModel{}} })
}

func newWebFixOn(t *testing.T, settingsYAML string, answers map[string]searchAnswer, source func(*db.DB, *config.Store) modelSource) (locateFix, *searchStub) {
	t.Helper()
	return newWebFixWith(t, settingsYAML, answers, nil, func(string) string { return "invented-search-key" }, source, time.Now)
}

func newWebFixWith(t *testing.T, settingsYAML string, answers map[string]searchAnswer, answer func(host, query string) searchAnswer, key func(string) string, source func(*db.DB, *config.Store) modelSource, now func() time.Time) (locateFix, *searchStub) {
	t.Helper()
	stub := &searchStub{next: http.DefaultTransport, answers: answers, answer: answer}
	http.DefaultTransport = stub
	t.Cleanup(func() { http.DefaultTransport = stub.next })
	settings := filepath.Join(t.TempDir(), "sifty.yaml")
	if err := os.WriteFile(settings, []byte(settingsYAML), 0o600); err != nil {
		t.Fatal(err)
	}
	store, _, err := config.Open(settings)
	if err != nil {
		t.Fatal(err)
	}
	d := openTestDB(t)
	web := fetchtest.NewMap()
	r := runner.New(d, nil, now, slog.Default())
	search := websearch.New(store, key, false, slog.Default())
	src := source(d, store)
	registerJobKinds(r, d, store, src, newCatalog(d, now), web, slog.Default(), false, now, formread.NewReader(web, formread.Embedded()), search, t.TempDir(), t.TempDir())
	base := newRouteServerSearching(t, d, r, candidate.Readers{PDF: candidate.ProgramText{Program: filepath.Join(t.TempDir(), "absent")}}, nil, src, search)
	go r.Start(t.Context())
	insertProfile(t, d, 1, "Backend Engineer")
	return locateFix{d: d, base: base, web: web}, stub
}

const (
	webListing = "https://jobs.aggregator.example.test/view/77"
	webTitle   = `"Backend Engineer" Acme Robotics`
	webCompany = "Acme Robotics"
)

func TestWebSearchAcceptsOnlyThePageOfThisJobAtThisCompany(t *testing.T) {
	aggregator := [2]string{"Backend Engineer - Acme Robotics | Indeed", "https://www.indeed.example.test/viewjob?jk=1"}
	posting := [2]string{"Backend Engineer at Acme Robotics", "https://boards.greenhouse.io/acme-robotics/jobs/4401"}
	cases := []struct {
		name    string
		results [][2]string
		found   string
	}{
		{"a posting on the employer's system is taken over an aggregator", [][2]string{aggregator, posting}, "https://boards.greenhouse.io/acme-robotics/jobs/4401"},
		{"a Greenhouse page title that starts with Job Application for is this job", [][2]string{{"Job Application for Backend Engineer at Acme Robotics", "https://boards.greenhouse.io/acme-robotics/jobs/4404"}}, "https://boards.greenhouse.io/acme-robotics/jobs/4404"},
		{"an aggregator page is not the employer's page", [][2]string{aggregator}, ""},
		{"a posting of the company with another title is not this job", [][2]string{{"Frontend Engineer at Acme Robotics", "https://boards.greenhouse.io/acme-robotics/jobs/4402"}}, ""},
		{"a posting of a similarly named company is not this company", [][2]string{{"Backend Engineer at Acme", "https://boards.greenhouse.io/acme/jobs/4403"}}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := newWebFix(t, "tavily", map[string]searchAnswer{webTitle: {status: 200, results: tc.results}})
			id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")

			f.shortlist(t, id)
			f.searched(t, 1)

			a := f.apply(t, id)
			if tc.found != "" {
				if a["via"] != "via employer site" || a["url"] != tc.found {
					t.Fatalf("apply = %v, want via employer site at %s", a, tc.found)
				}
				return
			}
			if a["via"] != "search for employer site" || a["url"] != webListing {
				t.Fatalf("apply = %v, want the listing offered with a new search", a)
			}
		})
	}
}

func TestNoWebSearchRequestIsMadeWithoutAProvider(t *testing.T) {
	posting := [2]string{"Backend Engineer at Acme Robotics", "https://boards.greenhouse.io/acme-robotics/jobs/4401"}
	f, stub := newWebFix(t, "none", map[string]searchAnswer{webTitle: {status: 200, results: [][2]string{posting}}})
	id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")

	f.shortlist(t, id)
	f.searched(t, 1)

	if asked := stub.asked(); len(asked) != 0 {
		t.Fatalf("outside requests %q with no provider set", asked)
	}
	if a := f.apply(t, id); a["via"] != "search for employer site" {
		t.Fatalf("apply = %v, want the manual search offered", a)
	}
}

func TestWebSearchQuotaRefusalIsStoredShownAndNotRetried(t *testing.T) {
	const quota = "Web search: the shared search quota is used up for today"
	f, stub := newWebFixWith(t, allProviders, nil, func(string, string) searchAnswer { return searchAnswer{status: 432} }, sharedKeys, fixedSource, time.Now)
	id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")

	f.shortlist(t, id)
	f.searched(t, 1)

	a := f.apply(t, id)
	if a["note"] != quota || a["search"] != true || a["sharedSearch"] != true {
		t.Fatalf("apply = %v, want the quota note, marked as a shared search note, and a new search offered", a)
	}
	if work, _ := apiGet(t, f.base, "/api/work"); work["webSearch"] != quota {
		t.Fatalf("work = %v, want the quota text for the status bar", work)
	}
	var jobs int
	f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='locate'`).Scan(&jobs)
	if asked := stub.asked(); len(asked) != 3 || jobs != 1 {
		t.Fatalf("searches asked %q with %d locate jobs, want one request to each provider and one job", asked, jobs)
	}

	if _, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/locate", id), map[string]any{"profile": 1}); status != http.StatusOK {
		t.Fatalf("locate: status %d", status)
	}
	f.searched(t, 2)
	if asked := stub.asked(); len(asked) != 3 {
		t.Fatalf("searches asked after a manual search = %q, want none: every provider is skipped until midnight", asked)
	}
	if a := f.apply(t, id); a["note"] != quota || a["search"] != true {
		t.Fatalf("apply after a manual search = %v, want the quota note and a new search offered again", a)
	}
}

func TestOwnKeyQuotaUsedUpIsNotRetried(t *testing.T) {
	const quota = "Web search: the Tavily quota is used up"
	f := newSharedFix(t, allProviders, sharedKeys)
	me := cookieOf(f.base)
	f.saveOwnKey(t, me, "tavily", "working")
	f.browserTakes(t, me, 1)

	id := f.vacancy(t, 0)
	f.shortlist(t, id)
	f.browserAnswers(t, me, f.browserSearch(t, me, webTitle), map[string]any{"failure": "limit"})
	f.searched(t, 1)

	a := f.apply(t, id)
	if a["note"] != quota || a["search"] != true || a["sharedSearch"] == true {
		t.Fatalf("apply = %v, want the own quota note and a new search offered, not marked as a shared search note", a)
	}
	if work, _ := apiGet(t, f.base, "/api/work"); work["webSearch"] != quota {
		t.Fatalf("work = %v, want the quota text for the status bar", work)
	}
	if task, ok := f.browserTakes(t, me, 1); ok {
		t.Fatalf("the browser was handed %v after the quota answer, want nothing handed by itself", task)
	}
	var jobs int
	f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='locate'`).Scan(&jobs)
	if asked := f.stub.asked(); len(asked) != 0 || jobs != 1 {
		t.Fatalf("shared requests %q and %d locate jobs, want none and one job", asked, jobs)
	}

	f.searchAgain(t, id)
	f.browserAnswers(t, me, f.browserSearch(t, me, webTitle), map[string]any{"failure": "limit"})
	f.searched(t, 2)
	if a := f.apply(t, id); a["note"] != quota || a["search"] != true {
		t.Fatalf("apply after a search by hand = %v, want the quota note and a new search offered again", a)
	}
}

func TestCareersPageGivesApplyByEmailOnlyForTheCompanysOwnAddress(t *testing.T) {
	cases := []struct {
		name, page, note string
	}{
		{"an address of the company's own domain", `<a href="mailto:careers@acme-robotics.test">Write to us</a>`, "Apply by e-mail: careers@acme-robotics.test"},
		{"an address of another domain", `<a href="mailto:jobs@staffing-agency.test">Our recruiter</a>`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := newWebFix(t, "tavily", map[string]searchAnswer{webCompany: {status: 200, results: [][2]string{{"Acme Robotics jobs - JobBoard", "https://www.jobboard.example.test/companies/acme-robotics"}, {"Acme Robotics", "https://acme-robotics.test/company"}}}})
			f.web.Set("https://acme-robotics.test/", fetchtest.MapEntry{Response: fetch.Response{Status: 200, ContentType: "text/html", Body: []byte("<html><body>" + tc.page + "</body></html>")}})
			id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")

			f.shortlist(t, id)
			f.searched(t, 1)

			a := f.apply(t, id)
			if got, _ := a["note"].(string); got != tc.note || a["url"] != webListing {
				t.Fatalf("apply = %v, want note %q and the listing", a, tc.note)
			}
		})
	}
}

func TestCareersPageLinkToAnyHostButAnAggregatorIsTheEmployerPage(t *testing.T) {
	const own = "https://jobs.unknown-ats.test/acme/backend-1"
	cases := []struct {
		name, page, found string
	}{
		{"a link with the job's title to a host of no known system", `<a href="` + own + `">Backend Engineer</a>`, own},
		{"a link with another title to a host of no known system", `<a href="` + own + `">Frontend Engineer</a>`, ""},
		{"a link with the job's title back to the listing's own host", `<a href="https://jobs.aggregator.example.test/view/78">Backend Engineer</a>`, ""},
		{"a link with the job's title to an aggregator", `<a href="https://www.linkedin.com/jobs/view/4242">Backend Engineer</a>`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, _ := newWebFix(t, "tavily", map[string]searchAnswer{webCompany: {status: 200, results: [][2]string{{"Acme Robotics", "https://acme-robotics.test/careers"}}}})
			f.web.Set("https://acme-robotics.test/", fetchtest.MapEntry{Response: fetch.Response{Status: 200, ContentType: "text/html", Body: []byte("<html><body>" + tc.page + "</body></html>")}})
			id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")

			f.shortlist(t, id)
			f.searched(t, 1)

			a := f.apply(t, id)
			if tc.found != "" {
				if a["via"] != "via employer site" || a["url"] != tc.found {
					t.Fatalf("apply = %v, want via employer site at %s", a, tc.found)
				}
				return
			}
			if a["via"] != "search for employer site" || a["url"] != webListing {
				t.Fatalf("apply = %v, want the listing offered with a new search", a)
			}
		})
	}
}

func TestAutomaticWebSearchWaitsAtDailyLimit(t *testing.T) {
	posting := [2]string{"Backend Engineer at Acme Robotics", "https://boards.greenhouse.io/acme-robotics/jobs/4401"}
	cases := []struct {
		name     string
		limit    int
		paused   bool
		manual   bool
		searches int
	}{
		{"the day's background calls reached the limit", 2, false, false, 0},
		{"the limit not reached", 5, false, false, 1},
		{"background work paused below the limit", 5, true, false, 0},
		{"a search the user starts at the reached limit", 2, false, true, 1},
		{"a search the user starts while background work is paused", 5, true, true, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gate *models.Gate
			f, stub := newWebFixOn(t, fmt.Sprintf("web_search: tavily\ndaily_model_limit: %d\n", tc.limit), map[string]searchAnswer{webTitle: {status: 200, results: [][2]string{posting}}},
				func(d *db.DB, store *config.Store) modelSource {
					gate = models.NewGate(d, store, false, nil, nil)
					return gate
				})
			for i := 0; i < 2; i++ {
				if _, err := f.d.Exec(`INSERT INTO model_call (created_at,kind,background,provider,model,chars_in,tokens_in,chars_out,tokens_out,duration_ms,outcome) VALUES (?,?,?,?,?,?,?,?,?,?,?)`,
					time.Now().UTC().Format(time.RFC3339), "reading", 1, "local", "tiny", 0, 0, 0, 0, 0, "ok"); err != nil {
					t.Fatal(err)
				}
			}
			if err := gate.SetPaused(t.Context(), tc.paused); err != nil {
				t.Fatal(err)
			}
			id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")

			if tc.manual {
				f.d.Exec(`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, quota, manual) VALUES (?, '', '', '', ?, '', '', 0)`, id, time.Now().UTC().Format(time.RFC3339))
				if _, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/locate", id), map[string]any{"profile": 1}); status != http.StatusOK {
					t.Fatalf("locate: status %d", status)
				}
			} else {
				f.shortlist(t, id)
			}
			if tc.searches > 0 {
				f.searched(t, 1)
			} else {
				waitFor(t, 5*time.Second, func() bool {
					var n int
					f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='locate' AND state='queued' AND error='Waiting to try again'`).Scan(&n)
					return n == 1
				})
			}

			var rows int
			f.d.QueryRow(`SELECT count(*) FROM model_call WHERE kind='web_search' AND background=? AND provider='tavily'`, btoi(!tc.manual)).Scan(&rows)
			if asked := stub.asked(); len(asked) != tc.searches || rows != tc.searches {
				t.Fatalf("searches asked %q and %d journal rows, want %d of each", asked, rows, tc.searches)
			}
		})
	}
}
