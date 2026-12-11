package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

var sharedCompanies = []string{"Acme Robotics", "Birchwood Analytics", "Cobalt Dynamics", "Delta Foundry", "Ember Networks", "Flint Studios", "Garnet Systems"}

type matching struct {
	mu      sync.Mutex
	finds   bool
	status  int
	refused map[string]bool
}

func (m *matching) refuse(hosts ...string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.refused = map[string]bool{}
	for _, h := range hosts {
		m.refused[h] = true
	}
}

func (m *matching) set(finds bool, status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.finds, m.status = finds, status
}

func (m *matching) answer(host, query string) searchAnswer {
	m.mu.Lock()
	defer m.mu.Unlock()
	company, titled := strings.CutPrefix(query, `"Backend Engineer" `)
	switch {
	case m.status != 0:
		return searchAnswer{status: m.status}
	case m.refused[host]:
		return searchAnswer{status: 432}
	case !m.finds || !titled:
		return searchAnswer{}
	}
	slug := strings.ToLower(strings.ReplaceAll(company, " ", "-"))
	return searchAnswer{results: [][2]string{{"Backend Engineer at " + company, "https://boards.greenhouse.io/" + slug + "/jobs/4401"}}}
}

type sharedFix struct {
	locateFix
	stub   *searchStub
	gate   *models.Gate
	clock  *testClock
	search *matching
}

func newSharedFix(t *testing.T, settings string, key func(string) string) sharedFix {
	t.Helper()
	m := &matching{}
	var gate *models.Gate
	clock := newTestClock()
	f, stub := newWebFixWith(t, settings, nil, m.answer, key, func(d *db.DB, store *config.Store) modelSource {
		gate = models.NewGate(d, store, false, nil, nil)
		return gate
	}, clock.Now)
	return sharedFix{f, stub, gate, clock, m}
}

func (f sharedFix) vacancy(t *testing.T, n int) int64 {
	t.Helper()
	return insertFullVacancy(t, f.d, fmt.Sprintf("https://jobs.aggregator.example.test/view/%d", 100+n), "Backend Engineer", sharedCompanies[n])
}

func (f sharedFix) searchedBefore(t *testing.T, id int64) {
	t.Helper()
	stamp := time.Now().UTC().Format(time.RFC3339)
	if _, err := f.d.Exec(`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, quota, manual) VALUES (?, '', '', '', ?, '', '', 0)`, id, stamp); err != nil {
		t.Fatal(err)
	}
}

func (f sharedFix) searchAgain(t *testing.T, id int64) {
	t.Helper()
	if _, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/locate", id), map[string]any{"profile": 1}); status != http.StatusOK {
		t.Fatalf("locate: status %d", status)
	}
}

func (f sharedFix) saveOwnKey(t *testing.T, who *http.Cookie, provider, state string) {
	t.Helper()
	if text, status := callAs(t, f.base, who, "POST", "/api/extension/search-key", map[string]any{"provider": provider, "state": state}); status != http.StatusNoContent {
		t.Fatalf("POST /api/extension/search-key = %d %s, want 204", status, text)
	}
}

func (f sharedFix) browserTakes(t *testing.T, who *http.Cookie, wait int) (map[string]any, bool) {
	t.Helper()
	text, status := callAs(t, f.base, who, "GET", fmt.Sprintf("/api/extension/tasks?wait=%d", wait), nil)
	if status == http.StatusNoContent {
		return nil, false
	}
	var task map[string]any
	if status != http.StatusOK || json.Unmarshal([]byte(text), &task) != nil {
		t.Fatalf("GET /api/extension/tasks = %d %s, want a task or 204", status, text)
	}
	return task, true
}

func (f sharedFix) browserSearch(t *testing.T, who *http.Cookie, query string) map[string]any {
	t.Helper()
	var task map[string]any
	waitFor(t, 20*time.Second, func() bool {
		var ok bool
		task, ok = f.browserTakes(t, who, 2)
		return ok
	})
	if task["type"] != "search" || task["provider"] != "tavily" || task["query"] != query {
		t.Fatalf("the browser was handed %v, want a Tavily search task for %q", task, query)
	}
	return task
}

func (f sharedFix) browserAnswers(t *testing.T, who *http.Cookie, task map[string]any, body map[string]any) {
	t.Helper()
	if text, status := callAs(t, f.base, who, "POST", fmt.Sprintf("/api/extension/tasks/%v", task["id"]), body); status != http.StatusNoContent {
		t.Fatalf("POST /api/extension/tasks/%v = %d %s, want 204", task["id"], status, text)
	}
}

func (f sharedFix) seed(t *testing.T, kind string, account any, n int, at time.Time) {
	t.Helper()
	for i := 0; i < n; i++ {
		if _, err := f.d.Exec(`INSERT INTO model_call (created_at,kind,background,provider,model,chars_in,tokens_in,chars_out,tokens_out,duration_ms,outcome,account) VALUES (?,?,1,'tavily','',0,0,0,0,0,'counted',?)`,
			at.UTC().Format(time.RFC3339), kind, account); err != nil {
			t.Fatal(err)
		}
	}
}

func (f sharedFix) count(t *testing.T, where string) int {
	t.Helper()
	var n int
	if err := f.d.QueryRow(`SELECT count(*) FROM model_call WHERE kind='web_search' AND ` + where).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (f sharedFix) member(t *testing.T) (*http.Cookie, int64) {
	t.Helper()
	accounts := auth.New(f.d, time.Now)
	id, err := accounts.Add(context.Background(), "grace", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	token, _, err := accounts.SignIn(context.Background(), "grace", testPassword, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	res, err := f.d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Grace","targetRoles":["Backend Engineer"]}')`, id)
	if err != nil {
		t.Fatal(err)
	}
	profile, _ := res.LastInsertId()
	return &http.Cookie{Name: auth.SessionCookie, Value: token}, profile
}

func (f sharedFix) waiting(t *testing.T, id int64, account int64) string {
	t.Helper()
	subject := fmt.Sprintf("%d:%d", account, id)
	var until string
	waitFor(t, 5*time.Second, func() bool {
		return f.d.QueryRow(`SELECT not_before FROM job WHERE kind='locate' AND subject=? AND state='queued' AND error='Waiting to try again'`, subject).Scan(&until) == nil
	})
	return until
}

func TestEachAccountMakesAtMostTenSharedSearchesADay(t *testing.T) {
	t.Run("step 4 is not made after step 3 used the tenth", func(t *testing.T) {
		f := newSharedFix(t, allProviders, sharedKeys)
		f.seed(t, "web_search", 1, 9, time.Now())
		f.search.set(false, 0)
		before := len(f.stub.asked())
		waitingAtTenth := f.vacancy(t, 0)
		f.shortlist(t, waitingAtTenth)
		until := f.waiting(t, waitingAtTenth, 1)
		if midnight := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour); !strings.HasPrefix(until, midnight.Format("2006-01-02T15:04:05")) {
			t.Errorf("step 4 of an automatic search waits until %s, want UTC midnight %s", until, midnight.Format(time.RFC3339))
		}
		if asked := f.stub.asked()[before:]; !slices.Equal(asked, []string{tavilyHost + ` "Backend Engineer" Acme Robotics`}) || f.count(t, "account=1") != 10 {
			t.Errorf("requests %q and %d rows after an automatic search whose step 3 used the tenth, want step 3's query only and 10 rows", asked, f.count(t, "account=1"))
		}

		f.d.Exec(`DELETE FROM model_call`)
		f.seed(t, "web_search", 1, 9, time.Now())
		before = len(f.stub.asked())
		cappedAtTenth := f.vacancy(t, 1)
		f.searchedBefore(t, cappedAtTenth)
		f.searchAgain(t, cappedAtTenth)
		waitFor(t, 5*time.Second, func() bool {
			return scalar(t, f.d, fmt.Sprintf(`SELECT quota FROM employer_page WHERE vacancy=%d`, cappedAtTenth)) == models.CapText
		})
		if asked := f.stub.asked()[before:]; !slices.Equal(asked, []string{tavilyHost + ` "Backend Engineer" Birchwood Analytics`}) || f.count(t, "account=1") != 10 {
			t.Errorf("requests %q and %d rows after a manual search whose step 3 used the tenth, want step 3's query only and 10 rows", asked, f.count(t, "account=1"))
		}
	})

	f := newSharedFix(t, allProviders, sharedKeys)
	_, graceProfile := f.member(t)
	v := []int64{f.vacancy(t, 0), f.vacancy(t, 1), f.vacancy(t, 2), f.vacancy(t, 3), f.vacancy(t, 4), f.vacancy(t, 5)}
	f.seed(t, "web_search", 1, 5, time.Now())

	f.shortlist(t, v[0])
	f.searched(t, 1)
	f.shortlist(t, v[1])
	f.searched(t, 2)
	f.search.set(true, 0)
	f.searchAgain(t, v[0])
	f.searched(t, 3)

	var kind, provider string
	var account, background int
	row := func(n int) {
		t.Helper()
		if err := f.d.QueryRow(`SELECT kind, provider, account, background FROM model_call WHERE kind='web_search' AND account=1 ORDER BY id LIMIT 1 OFFSET ?`, n-1).Scan(&kind, &provider, &account, &background); err != nil {
			t.Fatalf("row %d: %v", n, err)
		}
	}
	if n := f.count(t, "account=1"); n != 10 {
		t.Fatalf("journal rows of the first account = %d, want 5 seeded, 4 from two automatic searches and 1 from the manual one", n)
	}
	if row(9); kind != "web_search" || provider != "tavily" || account != 1 || background != 1 {
		t.Errorf("the 9th row = %s %s account %d background %d, want an automatic Tavily search of account 1", kind, provider, account, background)
	}
	if row(10); kind != "web_search" || provider != "tavily" || account != 1 || background != 0 {
		t.Errorf("the 10th row = %s %s account %d background %d, want a manual Tavily search of account 1", kind, provider, account, background)
	}
	if a := f.apply(t, v[0]); a["via"] != "via employer site" || a["sharedSearch"] == true {
		t.Fatalf("apply after the manual search = %v, want the page it found and no shared search mark", a)
	}
	asked := len(f.stub.asked())

	release := f.clock.Now().Add(time.Minute).UTC().Format(time.RFC3339)
	f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (?, ?, 'shortlist', '', ?)`, graceProfile, v[3], release)
	f.d.Exec(`INSERT INTO job (kind, subject, priority, state, error, not_before, created, updated) VALUES ('locate', ?, 0, 'queued', '', ?, ?, ?)`, runner.JobSubject(2, v[3]), release, release, release)

	f.shortlist(t, v[2])
	until := f.waiting(t, v[2], 1)
	midnight := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
	if !strings.HasPrefix(until, midnight.Format("2006-01-02T15:04:05")) {
		t.Errorf("the automatic search of the account at its cap waits until %s, want UTC midnight %s", until, midnight.Format(time.RFC3339))
	}

	f.searchAgain(t, v[1])
	f.searched(t, 4)
	if a := f.apply(t, v[1]); a["note"] != models.CapText || a["search"] != true || a["sharedSearch"] != true {
		t.Errorf("apply after a manual search at the cap = %v, want the cap text, marked as a shared search note, and a new search offered", a)
	}
	if work, _ := apiGet(t, f.base, "/api/work"); work["webSearch"] == models.CapText {
		t.Errorf("work = %v, want the status bar to leave out the cap's text", work)
	}
	if got := len(f.stub.asked()); got != asked {
		t.Fatalf("provider requests after the cap = %d, want the %d before it", got, asked)
	}

	if got := scalar(t, f.d, fmt.Sprintf(`SELECT not_before FROM job WHERE kind='locate' AND subject='%s'`, runner.JobSubject(2, v[3]))); got != release {
		t.Errorf("the second account's queued search is due at %s after the first account's wait, want it unmoved at %s", got, release)
	}
	f.clock.Advance(2 * time.Minute)
	waitFor(t, 5*time.Second, func() bool { return f.count(t, "account=2") == 1 })
	if got := len(f.stub.asked()); got != asked+1 {
		t.Errorf("provider requests after the second account's search = %d, want one more than %d", got, asked)
	}

	yesterday := time.Now().Add(-24 * time.Hour)
	if _, err := f.d.Exec(`UPDATE model_call SET created_at=? WHERE kind='web_search'`, yesterday.UTC().Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	f.clock.Advance(25 * time.Hour)
	waitFor(t, 5*time.Second, func() bool {
		return f.count(t, "account=1 AND created_at > '"+yesterday.UTC().Add(time.Hour).Format(time.RFC3339)+"'") == 1
	})
	if a := f.apply(t, v[2]); a["via"] != "via employer site" {
		t.Errorf("apply after midnight = %v, want the waiting search made and its page found", a)
	}

	f.d.Exec(`DELETE FROM model_call`)
	f.seed(t, "reading", 1, 10, time.Now())
	f.seed(t, "web_search", 1, 9, time.Now())
	f.searchedBefore(t, v[4])
	f.searchAgain(t, v[4])
	waitFor(t, 5*time.Second, func() bool { return f.count(t, "account=1") == 10 })

	f.d.Exec(`DELETE FROM model_call`)
	f.seed(t, "web_search", nil, 10, time.Now())
	f.searchedBefore(t, v[5])
	f.searchAgain(t, v[5])
	waitFor(t, 5*time.Second, func() bool { return f.count(t, "account=1") == 1 })

	f.d.Exec(`DELETE FROM model_call`)
	f.search.set(false, 432)
	extra := f.vacancy(t, 6)
	f.searchedBefore(t, extra)
	f.searchAgain(t, extra)
	waitFor(t, 5*time.Second, func() bool {
		return scalar(t, f.d, fmt.Sprintf(`SELECT quota FROM employer_page WHERE vacancy=%d`, extra)) != ""
	})
	if n := f.count(t, "1=1"); n != 0 {
		t.Errorf("journal rows after a search in which every provider was skipped = %d, want none", n)
	}
}

func TestOwnKeySearchUsesNoSharedKeyOrQuota(t *testing.T) {
	const posting = "https://boards.greenhouse.io/acme-robotics/jobs/4401"
	f := newSharedFix(t, allProviders, sharedKeys)
	me := cookieOf(f.base)
	f.web.Set(posting, fetchtest.MapEntry{Response: fetch.Response{URL: posting, Status: 200, ContentType: "text/html", Body: []byte("<html><head><title>Backend Engineer at Acme Robotics</title></head></html>")}})
	f.seed(t, "web_search", 1, 3, time.Now())
	f.saveOwnKey(t, me, "tavily", "working")
	f.browserTakes(t, me, 1)

	id := f.vacancy(t, 0)
	f.shortlist(t, id)
	task := f.browserSearch(t, me, webTitle)
	f.browserAnswers(t, me, task, map[string]any{"results": []map[string]string{{"title": "Backend Engineer at Acme Robotics", "url": posting}}})
	f.searched(t, 1)

	if a := f.apply(t, id); a["via"] != "via employer site" || a["url"] != posting {
		t.Fatalf("apply = %v, want the page the browser's search found", a)
	}
	if asked := f.stub.asked(); len(asked) != 0 {
		t.Errorf("requests %q to the shared providers, want none: the account searched with its own key", asked)
	}
	if n := f.count(t, "account=1"); n != 3 {
		t.Errorf("the account's shared searches today = %d, want the 3 it had: an own search is not counted in the 10", n)
	}
	if got := scalar(t, f.d, `SELECT count(*) FROM model_call WHERE kind='own_web_search' AND account=1 AND background=1 AND provider='tavily'`); got != "1" {
		t.Errorf("own search rows of the account = %s, want one background Tavily search listed", got)
	}
}

func (f sharedFix) providers(t *testing.T, who *http.Cookie) (names []string, on, keySet []bool, text string) {
	t.Helper()
	text, status := callAs(t, f.base, who, "GET", "/api/web-search", nil)
	var view struct {
		Providers []struct {
			Name   string
			On     bool
			KeySet bool
		}
	}
	if status != http.StatusOK || json.Unmarshal([]byte(text), &view) != nil {
		t.Fatalf("GET /api/web-search = %d %s", status, text)
	}
	for _, p := range view.Providers {
		names, on, keySet = append(names, p.Name), append(on, p.On), append(keySet, p.KeySet)
	}
	return names, on, keySet, text
}

func TestAProviderWithAKeyIsSwitchedOnAndSearchesFromTheServer(t *testing.T) {
	secret := sharedKeys("TAVILY_API_KEY")
	f := newSharedFix(t, "web_search: []\n", func(env string) string {
		if env == "TAVILY_API_KEY" {
			return secret
		}
		return ""
	})
	f.search.set(true, 0)
	admin := cookieOf(f.base)

	names, on, keySet, text := f.providers(t, admin)
	if !slices.Equal(names, []string{"tavily", "firecrawl", "langsearch"}) || !slices.Equal(keySet, []bool{true, false, false}) || slices.Contains(on, true) || strings.Contains(text, secret) {
		t.Fatalf("rows = %v switched on %v with keys %v in %s, want the three in order, only Tavily with a key, none on and no key shown", names, on, keySet, text)
	}

	f.shortlist(t, f.vacancy(t, 0))
	f.searched(t, 1)
	if asked := f.stub.asked(); len(asked) != 0 {
		t.Fatalf("requests %q with Tavily's key set but its switch off, want none", asked)
	}

	if text, status := callAs(t, f.base, admin, "PATCH", "/api/web-search", map[string]any{"name": "tavily", "on": true}); status != http.StatusOK || strings.Contains(text, secret) {
		t.Fatalf("switching Tavily on = %d %s, want 200 and no key", status, text)
	}
	if _, on, _, _ := f.providers(t, admin); !slices.Equal(on, []bool{true, false, false}) {
		t.Errorf("switched on after Tavily's switch = %v, want only Tavily", on)
	}
	if text, status := callAs(t, f.base, admin, "PATCH", "/api/web-search", map[string]any{"name": "firecrawl", "on": true}); status != http.StatusConflict || strings.Contains(text, secret) {
		t.Errorf("switching Firecrawl on without a key = %d %s, want 409", status, text)
	}
	if _, on, _, _ := f.providers(t, admin); !slices.Equal(on, []bool{true, false, false}) {
		t.Errorf("switched on after the refused switch = %v, want Firecrawl still off", on)
	}

	f.shortlist(t, f.vacancy(t, 1))
	f.searched(t, 2)
	if asked := f.stub.asked(); !slices.Equal(asked, []string{tavilyHost + ` "Backend Engineer" Birchwood Analytics`}) {
		t.Errorf("requests = %q, want one search with Tavily", asked)
	}
	if keys := f.stub.keys; !slices.Equal(keys, []string{tavilyHost + " Bearer " + secret}) {
		t.Errorf("keys sent = %q, want Tavily's key to Tavily only", keys)
	}
	if got := scalar(t, f.d, `SELECT count(*) FROM job WHERE params LIKE '%invented-%' OR subject LIKE '%invented-%' OR error LIKE '%invented-%'`); got != "0" {
		t.Errorf("job rows holding a key = %s, want none", got)
	}
}

func tableText(t *testing.T, d *db.DB, table string) string {
	t.Helper()
	rows, err := d.Query(`SELECT * FROM ` + table)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, _ := rows.Columns()
	var all strings.Builder
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		rows.Scan(ptrs...)
		fmt.Fprintln(&all, vals...)
	}
	return all.String()
}

func TestSharedKeysReachOnlyTheirOwnProvidersAndNoRouteShowsThem(t *testing.T) {
	f := newSharedFix(t, allProviders, sharedKeys)
	grace, _ := f.member(t)
	f.search.set(true, 0)
	f.search.refuse(tavilyHost, firecrawlHost)

	f.shortlist(t, f.vacancy(t, 0))
	f.searched(t, 1)

	secrets := []string{sharedKeys("TAVILY_API_KEY"), sharedKeys("FIRECRAWL_API_KEY"), sharedKeys("LANGSEARCH_API_KEY")}
	if want := []string{tavilyHost + " Bearer " + secrets[0], firecrawlHost + " Bearer " + secrets[1], langsearchHost + " Bearer " + secrets[2]}; !slices.Equal(f.stub.keys, want) {
		t.Fatalf("keys sent = %q, want each key to its own provider only: %q", f.stub.keys, want)
	}
	leaks := func(text string) bool {
		return slices.ContainsFunc(secrets, func(k string) bool { return strings.Contains(text, k) })
	}
	_, _, keySet, text := f.providers(t, cookieOf(f.base))
	if !slices.Equal(keySet, []bool{true, true, true}) || leaks(text) {
		t.Errorf("Settings rows = %s, want only that each key is set", text)
	}
	param := regexp.MustCompile(`\{[^}]+\}`)
	swept := 0
	for _, route := range server.Routes() {
		method, pattern, _ := strings.Cut(route.Pattern, " ")
		if method != "GET" {
			continue
		}
		for _, who := range []*http.Cookie{cookieOf(f.base), grace} {
			text, _ := callAs(t, f.base, who, "GET", param.ReplaceAllString(pattern, "1"), nil)
			if leaks(text) {
				t.Errorf("GET %s = %s, want no shared key", pattern, text)
			}
			swept++
		}
	}
	if swept < 40 {
		t.Errorf("only %d requests were swept", swept)
	}
	for _, table := range []string{"job", "model_call", "employer_page"} {
		if leaks(tableText(t, f.d, table)) {
			t.Errorf("table %s holds a shared key", table)
		}
	}
}
