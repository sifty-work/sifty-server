package main

import (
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

const braveHost = "api.search.brave.com"

type searchAnswer struct {
	status  int
	results [][2]string
}

type searchStub struct {
	next    http.RoundTripper
	answers map[string]searchAnswer
	mu      sync.Mutex
	queries []string
}

func (s *searchStub) RoundTrip(req *http.Request) (*http.Response, error) {
	if host := req.URL.Hostname(); host == "127.0.0.1" || host == "localhost" {
		return s.next.RoundTrip(req)
	}
	q := req.URL.Query().Get("q")
	s.mu.Lock()
	s.queries = append(s.queries, req.URL.Host+" "+q)
	s.mu.Unlock()
	if req.URL.Host != braveHost {
		return nil, fmt.Errorf("no network in tests: %s", req.URL.Host)
	}
	a, ok := s.answers[q]
	if !ok {
		a.status = http.StatusOK
	}
	items := make([]string, len(a.results))
	for i, r := range a.results {
		items[i] = fmt.Sprintf(`{"title":%q,"url":%q}`, r[0], r[1])
	}
	body := `{"web":{"results":[` + strings.Join(items, ",") + `]}}`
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
	stub := &searchStub{next: http.DefaultTransport, answers: answers}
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
	r := runner.New(d, nil, time.Now, slog.Default())
	search := websearch.New(store, func(string) string { return "invented-search-key" }, false, slog.Default())
	registerJobKinds(r, d, store, source(d, store), catalog.New(d, time.Now), web, slog.Default(), false, time.Now, formread.NewReader(web, formread.Embedded()), search, t.TempDir(), t.TempDir())
	base := newRouteServer(t, d, r)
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
			f, _ := newWebFix(t, "brave", map[string]searchAnswer{webTitle: {status: 200, results: tc.results}})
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
	const quota = "Web search: the Brave quota is used up"
	f, stub := newWebFix(t, "brave", map[string]searchAnswer{webTitle: {status: http.StatusTooManyRequests}})
	id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")

	f.shortlist(t, id)
	f.searched(t, 1)

	a := f.apply(t, id)
	if a["note"] != quota || a["search"] != true {
		t.Fatalf("apply = %v, want the quota note and a new search offered", a)
	}
	if work, _ := apiGet(t, f.base, "/api/work"); work["webSearch"] != quota {
		t.Fatalf("work = %v, want the quota text for the status bar", work)
	}
	var jobs int
	f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='locate'`).Scan(&jobs)
	if asked := stub.asked(); len(asked) != 1 || jobs != 1 {
		t.Fatalf("searches asked %q with %d locate jobs, want one search and one job", asked, jobs)
	}

	if _, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/locate", id), map[string]any{"profile": 1}); status != http.StatusOK {
		t.Fatalf("locate: status %d", status)
	}
	f.searched(t, 2)
	if asked := stub.asked(); len(asked) != 2 {
		t.Fatalf("searches asked after a manual search = %q, want one more", asked)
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
			f, _ := newWebFix(t, "brave", map[string]searchAnswer{webCompany: {status: 200, results: [][2]string{{"Acme Robotics jobs - JobBoard", "https://www.jobboard.example.test/companies/acme-robotics"}, {"Acme Robotics", "https://acme-robotics.test/company"}}}})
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
			f, _ := newWebFix(t, "brave", map[string]searchAnswer{webCompany: {status: 200, results: [][2]string{{"Acme Robotics", "https://acme-robotics.test/careers"}}}})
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
		searches int
	}{
		{"the day's background calls reached the limit", 2, false, 0},
		{"the limit not reached", 5, false, 1},
		{"background work paused below the limit", 5, true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gate *models.Gate
			f, stub := newWebFixOn(t, fmt.Sprintf("web_search: brave\ndaily_model_limit: %d\n", tc.limit), map[string]searchAnswer{webTitle: {status: 200, results: [][2]string{posting}}},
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

			f.shortlist(t, id)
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
			f.d.QueryRow(`SELECT count(*) FROM model_call WHERE kind='web_search' AND background=1 AND provider='brave'`).Scan(&rows)
			if asked := stub.asked(); len(asked) != tc.searches || rows != tc.searches {
				t.Fatalf("searches asked %q and %d journal rows, want %d of each", asked, rows, tc.searches)
			}
		})
	}
}
