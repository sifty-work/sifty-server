package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
)

const (
	acmeBoard    = "https://boards.greenhouse.io/acme"
	orbitBoard   = "https://boards.greenhouse.io/orbit"
	sourcesFull  = "You have 50 sources, the most an account can have. Remove one to add another."
	notAJobSite  = "This doesn't look like a job site."
	sourceIsGone = "This source is no longer in the list. Refresh the page."
)

type recorded struct {
	url, contentType, body string
	status                 int
	delay                  time.Duration
}

func writeReplay(t *testing.T, pages ...recorded) string {
	t.Helper()
	dir := t.TempDir()
	type entry struct {
		URL         string `json:"url"`
		Status      int    `json:"status"`
		ContentType string `json:"content_type"`
		BodyFile    string `json:"body_file"`
		DelayMS     int64  `json:"delay_ms,omitempty"`
	}
	index := struct {
		Entries []entry `json:"entries"`
	}{Entries: []entry{}}
	for i, p := range pages {
		name := fmt.Sprintf("page-%d", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(p.body), 0600); err != nil {
			t.Fatal(err)
		}
		index.Entries = append(index.Entries, entry{p.url, p.status, p.contentType, name, p.delay.Milliseconds()})
	}
	data, _ := json.Marshal(index)
	if err := os.WriteFile(filepath.Join(dir, "index.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func greenhouseBoard(board, company string, jobs ...string) recorded {
	return recorded{
		url:         "https://boards-api.greenhouse.io/v1/boards/" + board + "/jobs?content=true",
		status:      200,
		contentType: "application/json",
		body:        `{"company":{"name":"` + company + `"},"jobs":[` + strings.Join(jobs, ",") + `]}`,
	}
}

func htmlPage(address, title, heading string) recorded {
	return recorded{url: address, status: 200, contentType: "text/html; charset=utf-8",
		body: "<html><head><title>" + title + "</title></head><body><h1>" + heading + "</h1><p>A small team in a quiet town.</p></body></html>"}
}

func refusedPage(address string) recorded {
	return recorded{url: address, status: 403, contentType: "text/html", body: "<html><body>Forbidden</body></html>"}
}

func startOwnSources(t *testing.T, pages ...recorded) (base, dir string, log *lockedBuffer) {
	t.Helper()
	dir = t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte("collection:\n  auto: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	log = &lockedBuffer{}
	port, cancel := startServerWithStderr(t, dir, true, log, "--replay", writeReplay(t, pages...))
	t.Cleanup(cancel)
	return fmt.Sprintf("http://127.0.0.1:%d", port), dir, log
}

type ownSource struct {
	Key     string `json:"key"`
	URL     string `json:"url"`
	Enabled bool   `json:"enabled"`
}

func sourcesOf(t *testing.T, base string, who *http.Cookie) []ownSource {
	t.Helper()
	text, status := callAs(t, base, who, "GET", "/api/sources", nil)
	var out struct {
		Sources []ownSource `json:"sources"`
	}
	if status != 200 || json.Unmarshal([]byte(text), &out) != nil {
		t.Fatalf("GET /api/sources = %d %s, want 200 with the account's sources", status, text)
	}
	return out.Sources
}

func sourceURLs(list []ownSource) []string {
	var urls []string
	for _, s := range list {
		urls = append(urls, s.URL)
	}
	slices.Sort(urls)
	return urls
}

func keyOf(t *testing.T, base string, who *http.Cookie, address string) string {
	t.Helper()
	for _, s := range sourcesOf(t, base, who) {
		if s.URL == address {
			return s.Key
		}
	}
	t.Fatalf("the account does not list %s among its sources", address)
	return ""
}

func addSource(t *testing.T, base string, who *http.Cookie, address string) (string, int) {
	t.Helper()
	return callAs(t, base, who, "POST", "/api/sources", map[string]any{"url": address})
}

func mustAddSource(t *testing.T, base string, who *http.Cookie, address string) {
	t.Helper()
	if text, status := addSource(t, base, who, address); status != 200 {
		t.Fatalf("adding %s = %d %s, want 200", address, status, text)
	}
}

func switchSource(t *testing.T, base string, who *http.Cookie, address string, on bool) {
	t.Helper()
	if text, status := callAs(t, base, who, "PATCH", "/api/sources", map[string]any{"key": keyOf(t, base, who, address), "enabled": on}); status != 200 {
		t.Fatalf("switching %s = %d %s, want 200", address, status, text)
	}
}

func removeSource(t *testing.T, base string, who *http.Cookie, address string) {
	t.Helper()
	if text, status := callAs(t, base, who, "DELETE", "/api/sources", map[string]any{"key": keyOf(t, base, who, address)}); status != 200 {
		t.Fatalf("removing %s = %d %s, want 200", address, status, text)
	}
}

func targetRoles(t *testing.T, base string, who *http.Cookie, roles ...string) {
	t.Helper()
	text, status := callAs(t, base, who, "GET", "/api/profiles", nil)
	var list struct {
		Profiles []struct {
			ID     int64 `json:"id"`
			Active bool  `json:"active"`
		} `json:"profiles"`
	}
	if status != 200 || json.Unmarshal([]byte(text), &list) != nil || len(list.Profiles) == 0 {
		t.Fatalf("GET /api/profiles = %d %s, want the account's profiles", status, text)
	}
	id := list.Profiles[0].ID
	for _, p := range list.Profiles {
		if p.Active {
			id = p.ID
		}
	}
	if text, status := callAs(t, base, who, "PATCH", fmt.Sprintf("/api/profiles/%d", id), map[string]any{"targetRoles": roles}); status != 200 {
		t.Fatalf("setting the target roles = %d %s, want 200", status, text)
	}
}

func collectAs(t *testing.T, base, dir string, who *http.Cookie) {
	t.Helper()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	settled := func(after int64) (int64, bool) {
		var last, open int64
		d.QueryRow(`SELECT COALESCE(MAX(id), 0), COALESCE(SUM(state NOT IN ('done', 'failed', 'interrupted')), 0) FROM job WHERE kind = 'collect' AND id > ?`, after).Scan(&last, &open)
		return last, open == 0
	}
	var before int64
	waitFor(t, 10*time.Second, func() bool {
		var idle bool
		before, idle = settled(0)
		return idle
	})
	if text, status := callAs(t, base, who, "POST", "/api/collection/start", map[string]any{"force": true}); status != 200 {
		t.Fatalf("starting a collection run = %d %s, want 200", status, text)
	}
	waitFor(t, 10*time.Second, func() bool {
		last, idle := settled(before)
		return last > before && idle
	})
}

type shownList struct {
	titles  []string
	ids     map[string]int64
	inbox   float64
	sources []string
	empty   string
}

func listAs(t *testing.T, base string, who *http.Cookie, query string) shownList {
	t.Helper()
	text, status := callAs(t, base, who, "GET", "/api/vacancies"+query, nil)
	var out struct {
		Rows []struct {
			ID    int64  `json:"id"`
			Title string `json:"title"`
		} `json:"rows"`
		Counts       map[string]float64 `json:"counts"`
		SourceCounts []struct {
			Name string `json:"name"`
		} `json:"sourceCounts"`
		Empty string `json:"empty"`
	}
	if status != 200 || json.Unmarshal([]byte(text), &out) != nil {
		t.Fatalf("GET /api/vacancies%s = %d %s, want 200", query, status, text)
	}
	l := shownList{ids: map[string]int64{}, inbox: out.Counts["inbox"], empty: out.Empty}
	for _, r := range out.Rows {
		l.titles = append(l.titles, r.Title)
		l.ids[r.Title] = r.ID
	}
	slices.Sort(l.titles)
	for _, s := range out.SourceCounts {
		l.sources = append(l.sources, s.Name)
	}
	return l
}

func storeWithoutRun(t *testing.T, dir, address, title, company, source string) {
	t.Helper()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, _, err := newCatalog(d, time.Now).Upsert(context.Background(), listing.Posting{
		URL:       address,
		Title:     title,
		Company:   company,
		Text:      "<p>Join the " + title + " team at " + company + ". Full-time position building distributed systems with a friendly team.</p>",
		TextState: listing.TextFull,
	}, source); err != nil {
		t.Fatalf("store a vacancy without a run: %v", err)
	}
}

func TestEveryAccountManagesOnlyItsOwnSources(t *testing.T) {
	base, dir, _ := startOwnSources(t,
		greenhouseBoard("acme", "Acme", boardJob("acme", 1, "Platform Engineer")),
		greenhouseBoard("orbit", "Orbit", boardJob("orbit", 2, "Payments Engineer")))
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "grace", false)

	mustAddSource(t, base, admin, acmeBoard)
	if text, status := addSource(t, base, member, orbitBoard); status != 200 {
		t.Fatalf("a member adding a job board = %d %s, want 200", status, text)
	}
	if got := sourceURLs(sourcesOf(t, base, admin)); !slices.Equal(got, []string{acmeBoard}) {
		t.Errorf("the administrator's sources = %v, want only its own %s", got, acmeBoard)
	}
	if got := sourceURLs(sourcesOf(t, base, member)); !slices.Equal(got, []string{orbitBoard}) {
		t.Errorf("the member's sources = %v, want only its own %s", got, orbitBoard)
	}

	adminKey := keyOf(t, base, admin, acmeBoard)
	for _, call := range []struct {
		method string
		body   map[string]any
	}{
		{"PATCH", map[string]any{"key": adminKey, "enabled": false}},
		{"DELETE", map[string]any{"key": adminKey}},
	} {
		if text, status := callAs(t, base, member, call.method, "/api/sources", call.body); status != 404 || !strings.Contains(text, sourceIsGone) {
			t.Errorf("%s of the administrator's source by the member = %d %s, want 404 %q", call.method, status, text, sourceIsGone)
		}
	}
	if got := sourcesOf(t, base, admin); len(got) != 1 || got[0].URL != acmeBoard || !got[0].Enabled {
		t.Errorf("the administrator's sources after the member's calls = %+v, want %s still there and switched on", got, acmeBoard)
	}
}

func TestAnAccountHoldsAtMostFiftySources(t *testing.T) {
	base, dir, _ := startOwnSources(t)
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "grace", false)
	address := func(n int) string { return fmt.Sprintf("https://contoso.example/jobs/team-%d", n) }

	for n := 1; n <= 50; n++ {
		mustAddSource(t, base, member, address(n))
	}
	if text, status := addSource(t, base, member, address(51)); status != 422 || !strings.Contains(text, sourcesFull) {
		t.Errorf("a 51st source = %d %s, want 422 %q", status, text, sourcesFull)
	}
	if got := sourcesOf(t, base, member); len(got) != 50 {
		t.Errorf("the account holds %d sources after the refusal, want 50", len(got))
	}
	if text, status := addSource(t, base, admin, address(51)); status != 200 {
		t.Errorf("another account adding the same address = %d %s, want 200", status, text)
	}

	removeSource(t, base, member, address(1))
	if text, status := addSource(t, base, member, address(51)); status != 200 {
		t.Errorf("a source after removing one of 50 = %d %s, want 200", status, text)
	}
	if got := sourceURLs(sourcesOf(t, base, member)); len(got) != 50 || !slices.Contains(got, address(51)) || slices.Contains(got, address(1)) {
		t.Errorf("the account's sources = %d, want 50 with the new one and without the removed one", len(got))
	}
}

func TestANewSourceIsAcceptedOnlyWhenItLooksLikeAJobSite(t *testing.T) {
	base, _, _ := startOwnSources(t,
		greenhouseBoard("acme", "Acme", boardJob("acme", 1, "Platform Engineer")),
		htmlPage("https://northwind.example/about-us", "Careers at Northwind", "Who we are"),
		htmlPage("https://globex.example/team", "Globex", "Open vacancies"),
		htmlPage("https://initech.example/blog", "Initech blog", "News"),
		refusedPage("https://hooli.example/jobs"),
		refusedPage("https://umbrella.example/contact"))
	admin := cookieOf(base)

	rows := []struct {
		address, why string
		accepted     bool
	}{
		{acmeBoard, "Sifty finds vacancies on its page", true},
		{"https://northwind.example/about-us", "the page's title names careers", true},
		{"https://globex.example/team", "a heading names vacancies", true},
		{"https://hooli.example/jobs", "the page cannot be read and the address names jobs", true},
		{"https://umbrella.example/contact", "the page cannot be read and the address names no jobs", false},
		{"https://initech.example/blog", "the page is read and nothing on it or in the address names jobs", false},
	}
	for _, row := range rows {
		text, status := addSource(t, base, admin, row.address)
		switch {
		case row.accepted && status != 200:
			t.Errorf("adding %s, where %s = %d %s, want 200", row.address, row.why, status, text)
		case !row.accepted && (status != 422 || !strings.Contains(text, notAJobSite)):
			t.Errorf("adding %s, where %s = %d %s, want 422 %q", row.address, row.why, status, text, notAJobSite)
		}
	}
	listed := sourceURLs(sourcesOf(t, base, admin))
	for _, row := range rows {
		if slices.Contains(listed, row.address) != row.accepted {
			t.Errorf("%s in the account's sources = %v, want %v", row.address, !row.accepted, row.accepted)
		}
	}
}

func TestARunVisitsSignedInAccountsEnabledSourcesOncePerAddress(t *testing.T) {
	base, dir, log := startOwnSources(t, greenhouseBoard("acme", "Acme", boardJob("acme", 1, "Platform Engineer")))
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "grace", false)
	_, away := makeMember(t, base, dir, "hedy", false)
	const shared, paused, absent = "https://shared.example/jobs", "https://paused.example/jobs", "https://absent.example/jobs"

	for _, who := range []*http.Cookie{admin, member} {
		targetRoles(t, base, who, "Platform Engineer")
		mustAddSource(t, base, who, acmeBoard)
	}
	mustAddSource(t, base, admin, shared)
	mustAddSource(t, base, member, paused)
	switchSource(t, base, member, paused, false)
	mustAddSource(t, base, away, absent)
	if text, status := callAs(t, base, away, "DELETE", "/api/session", nil); status >= 300 {
		t.Fatalf("signing the third account out = %d %s", status, text)
	}

	fetches := func(address string) int { return strings.Count(log.String(), "not recorded "+address) }
	before := map[string]int{shared: fetches(shared), paused: fetches(paused), absent: fetches(absent)}
	collectAs(t, base, dir, member)
	once := fetches(shared) - before[shared]
	if once == 0 {
		t.Fatalf("a run started by a member did not request %s, an enabled source of a signed-in account", shared)
	}

	mustAddSource(t, base, member, shared)
	before[shared] = fetches(shared)
	collectAs(t, base, dir, member)
	if got := fetches(shared) - before[shared]; got != once {
		t.Errorf("%s held by two signed-in accounts was requested %d times in a run, want %d as when one account held it", shared, got, once)
	}
	for _, address := range []string{paused, absent} {
		if got := fetches(address) - before[address]; got != 0 {
			t.Errorf("%s was requested %d times by the runs, want none: it is switched off or its account is signed out", address, got)
		}
	}

	fromAdmin, fromMember := listAs(t, base, admin, ""), listAs(t, base, member, "")
	id, ok := fromAdmin.ids["Platform Engineer"]
	if !ok || fromMember.ids["Platform Engineer"] != id {
		t.Errorf("the board's vacancy in the Inbox: administrator %v, member %v, want the same stored vacancy in both", fromAdmin.ids, fromMember.ids)
	}
}

func TestListsShowOwnSourcesDecisionsAndEarlierVacancies(t *testing.T) {
	base, dir, _ := startOwnSources(t,
		greenhouseBoard("acme", "Acme", boardJob("acme", 1, "Platform Engineer")),
		greenhouseBoard("orbit", "Orbit", boardJob("orbit", 2, "Payments Engineer")))
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "grace", false)
	const emptyInbox = "Inbox zero. Collect more jobs in Settings → Sources."
	if got := listAs(t, base, member, "").empty; got != emptyInbox {
		t.Errorf("a member's empty Inbox says %q, want %q", got, emptyInbox)
	}

	for _, who := range []*http.Cookie{admin, member} {
		targetRoles(t, base, who, "Platform Engineer", "Payments Engineer", "Search Engineer")
	}
	mustAddSource(t, base, admin, acmeBoard)
	if text, status := addSource(t, base, member, orbitBoard); status != 200 {
		t.Fatalf("a member adding a job board = %d %s, want 200", status, text)
	}
	storeWithoutRun(t, dir, "https://zenith.example/jobs/search", "Search Engineer", "Zenith", "https://zenith.example/jobs")
	collectAs(t, base, dir, admin)
	acmeKey, orbitKey := keyOf(t, base, admin, acmeBoard), keyOf(t, base, member, orbitBoard)

	for _, c := range []struct {
		who                      *http.Cookie
		name, own, foreign       string
		ownSource, foreignSource string
	}{
		{admin, "administrator", "Platform Engineer", "Payments Engineer", acmeKey, orbitKey},
		{member, "member", "Payments Engineer", "Platform Engineer", orbitKey, acmeKey},
	} {
		l := listAs(t, base, c.who, "")
		if want := []string{c.own, "Search Engineer"}; !slices.Equal(l.titles, sortedCopy(want)) || l.inbox != 2 {
			t.Errorf("the %s's Inbox = %v counting %v, want %v: its own source's vacancy and the one stored earlier", c.name, l.titles, l.inbox, sortedCopy(want))
		}
		if !slices.Contains(l.sources, c.ownSource) || slices.Contains(l.sources, c.foreignSource) {
			t.Errorf("the %s's Sources filter = %v, want %s and not %s", c.name, l.sources, c.ownSource, c.foreignSource)
		}
		if found := listAs(t, base, c.who, "?q="+url.QueryEscape(c.foreign)); len(found.titles) != 0 {
			t.Errorf("the %s's search for %q = %v, want nothing: another account's source listed it", c.name, c.foreign, found.titles)
		}
		if found := listAs(t, base, c.who, "?q="+url.QueryEscape(c.own)); !slices.Equal(found.titles, []string{c.own}) {
			t.Errorf("the %s's search for %q = %v, want its own source's vacancy", c.name, c.own, found.titles)
		}
	}

	switchSource(t, base, admin, acmeBoard, false)
	if l := listAs(t, base, admin, ""); !slices.Contains(l.titles, "Platform Engineer") {
		t.Errorf("the administrator's Inbox after switching its source off = %v, want its vacancy still there", l.titles)
	}
}

func sortedCopy(s []string) []string {
	out := slices.Clone(s)
	slices.Sort(out)
	return out
}

func TestRemovingASourceTakesItsVacanciesOutOfInbox(t *testing.T) {
	const feed = "https://feeds.example.com/jobs.xml"
	base, dir, _ := startOwnSources(t,
		greenhouseBoard("acme", "Acme", boardJob("acme", 1, "Platform Engineer"), boardJob("acme", 2, "Payments Engineer"), boardJob("acme", 3, "Search Engineer")),
		recorded{url: feed, status: 200, contentType: "application/rss+xml", body: "<rss><channel>" + feedItem("s", "Search Engineer", "Acme") + "</channel></rss>"})
	other := cookieOf(base)
	_, owner := makeMember(t, base, dir, "grace", false)
	roles := []string{"Platform Engineer", "Payments Engineer", "Search Engineer", "Data Engineer"}
	for _, who := range []*http.Cookie{owner, other} {
		targetRoles(t, base, who, roles...)
		mustAddSource(t, base, who, acmeBoard)
	}
	mustAddSource(t, base, owner, feed)
	collectAs(t, base, dir, owner)
	storeWithoutRun(t, dir, "https://boards.greenhouse.io/acme/jobs/9", "Data Engineer", "Acme", keyOf(t, base, owner, acmeBoard))

	all := sortedCopy(roles)
	if got := listAs(t, base, owner, ""); !slices.Equal(got.titles, all) {
		t.Fatalf("the owner's Inbox before removing = %v, want %v", got.titles, all)
	}
	shortlisted := listAs(t, base, owner, "").ids["Platform Engineer"]
	if text, status := callAs(t, base, owner, "POST", fmt.Sprintf("/api/vacancies/%d/decision", shortlisted), map[string]any{"from": "inbox", "to": "shortlist"}); status != 200 {
		t.Fatalf("shortlisting = %d %s, want 200", status, text)
	}

	removeSource(t, base, owner, acmeBoard)
	if got := listAs(t, base, owner, ""); !slices.Equal(got.titles, []string{"Search Engineer"}) || got.inbox != 1 {
		t.Errorf("the owner's Inbox after removing the board = %v counting %v, want only the vacancy its feed also lists", got.titles, got.inbox)
	}
	if got := listAs(t, base, owner, "?stage=shortlist"); !slices.Equal(got.titles, []string{"Platform Engineer"}) {
		t.Errorf("the owner's Shortlist after removing the board = %v, want the shortlisted vacancy", got.titles)
	}
	if got := listAs(t, base, other, ""); !slices.Equal(got.titles, all) {
		t.Errorf("another account holding the board sees %v, want %v", got.titles, all)
	}
}

func TestAttentionCountsOnlyTheAccountsOwnEnabledSources(t *testing.T) {
	base, dir, _ := startOwnSources(t)
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "grace", false)
	const alpha, beta, gamma = "https://alpha.example/jobs", "https://beta.example/jobs", "https://gamma.example/jobs"
	mustAddSource(t, base, admin, alpha)
	mustAddSource(t, base, admin, beta)
	mustAddSource(t, base, member, beta)
	switchSource(t, base, member, beta, false)
	mustAddSource(t, base, member, gamma)
	keys := []string{keyOf(t, base, admin, alpha), keyOf(t, base, admin, beta), keyOf(t, base, member, gamma)}

	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	start := time.Now().Add(-3 * time.Hour).UTC()
	for i := range 3 {
		at := start.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)
		res, err := d.Exec(`INSERT INTO job (kind, subject, priority, state, error, not_before, created, updated) VALUES ('collect', '', 0, 'done', '', ?, ?, ?)`, at, at, at)
		if err != nil {
			t.Fatal(err)
		}
		job, _ := res.LastInsertId()
		for _, key := range keys {
			if _, err := d.Exec(`INSERT INTO source_run (job_id, source, started, finished, status, error) VALUES (?, ?, ?, ?, 'error', 'Not found')`, job, key, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}

	for _, c := range []struct {
		who  *http.Cookie
		name string
		want string
	}{
		{admin, "administrator", "2 sources need attention"},
		{member, "member", "1 source needs attention"},
	} {
		text, status := callAs(t, base, c.who, "GET", "/api/status", nil)
		var out struct {
			Attention *struct {
				Text string `json:"text"`
			} `json:"attention"`
		}
		json.Unmarshal([]byte(text), &out)
		if status != 200 || out.Attention == nil || out.Attention.Text != c.want {
			t.Errorf("the %s's status = %d %s, want attention %q", c.name, status, text, c.want)
		}
	}
}

const sharedText = "Join the platform team to build and run the services that collect, store and search job listings for thousands of people every day. You will own reliability, write Go and work closely with a small friendly team."

func ownFeed(address string, delay time.Duration, items ...string) recorded {
	return recorded{url: address, status: 200, contentType: "application/rss+xml", delay: delay,
		body: "<rss><channel>" + strings.Join(items, "") + "</channel></rss>"}
}

func feedEntry(address, title, company, text string) string {
	return "<item><title>" + title + "</title><link>" + address + "</link><company>" + company + "</company><description>" + text + "</description></item>"
}

func storedVacancy(t *testing.T, dir, address string) (id int64, count int, sources []string) {
	t.Helper()
	canon, err := listing.Canonical(address)
	if err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.QueryRow(`SELECT COUNT(*), COALESCE(MIN(id), 0) FROM vacancy WHERE url = ?`, canon).Scan(&count, &id)
	rows, err := d.Query(`SELECT source FROM vacancy_source WHERE vacancy_id = ? ORDER BY source`, id)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		rows.Scan(&s)
		sources = append(sources, s)
	}
	return id, count, sources
}

func TestAVacancyPageNamesNoSourceOfAnotherAccount(t *testing.T) {
	const alphaFeed, betaFeed = "https://alpha.example/jobs/feed.xml?team=secret-a", "https://beta.example/jobs/feed.xml?team=secret-b"
	const vacancy = "https://jobs.gamma.example/jobs/42"
	item := feedEntry(vacancy, "Platform Engineer", "Gamma", sharedText)
	base, dir, _ := startOwnSources(t, ownFeed(alphaFeed, 0, item), ownFeed(betaFeed, 0, item))
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "grace", false)
	targetRoles(t, base, admin, "Platform Engineer")
	targetRoles(t, base, member, "Platform Engineer")
	mustAddSource(t, base, admin, alphaFeed)
	mustAddSource(t, base, member, betaFeed)
	collectAs(t, base, dir, admin)
	collectAs(t, base, dir, member)

	id, count, _ := storedVacancy(t, dir, vacancy)
	if count != 1 {
		t.Fatalf("the catalogue holds %d vacancies for %s, want one", count, vacancy)
	}
	for _, c := range []struct {
		who                 *http.Cookie
		name, own           string
		foreignHost, secret string
	}{
		{member, "member", betaFeed, "alpha.example", "secret-a"},
		{admin, "administrator", alphaFeed, "beta.example", "secret-b"},
	} {
		text, status := callAs(t, base, c.who, "GET", fmt.Sprintf("/api/vacancies/%d", id), nil)
		var view struct {
			Sources []struct {
				Name string `json:"name"`
				URL  string `json:"url"`
			} `json:"sources"`
		}
		if status != 200 || json.Unmarshal([]byte(text), &view) != nil {
			t.Errorf("the %s opening the vacancy both feeds list = %d %s, want 200", c.name, status, text)
			continue
		}
		shown, _ := json.Marshal(view.Sources)
		if !slices.ContainsFunc(view.Sources, func(s struct {
			Name string `json:"name"`
			URL  string `json:"url"`
		}) bool {
			return s.URL == c.own
		}) {
			t.Errorf("the %s's vacancy page lists sources %s, want its own feed %s", c.name, shown, c.own)
		}
		if strings.Contains(string(shown), c.foreignHost) || strings.Contains(string(shown), c.secret) {
			t.Errorf("the %s's vacancy page lists sources %s, want nothing of another account's feed (%s, %s)", c.name, shown, c.foreignHost, c.secret)
		}
	}
}

func TestAVacancyTwoSourcesReadAtTheSameTimeListIsLinkedToBoth(t *testing.T) {
	const alphaFeed, betaFeed = "https://alpha.example/jobs/feed.xml", "https://beta.example/jobs/feed.xml"
	const vacancy = "https://jobs.gamma.example/jobs/7"
	item := feedEntry(vacancy, "Platform Engineer", "Gamma", "")
	page := recorded{url: vacancy, status: 200, contentType: "text/html; charset=utf-8", delay: 3 * time.Second,
		body: "<html><head><title>Platform Engineer at Gamma</title></head><body><h1>Platform Engineer</h1><p>" + sharedText + "</p></body></html>"}
	base, dir, _ := startOwnSources(t, ownFeed(alphaFeed, 0, item), ownFeed(betaFeed, time.Second, item), page)
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "grace", false)
	targetRoles(t, base, admin, "Platform Engineer")
	targetRoles(t, base, member, "Platform Engineer")
	mustAddSource(t, base, admin, alphaFeed)
	mustAddSource(t, base, member, betaFeed)
	alphaKey, betaKey := keyOf(t, base, admin, alphaFeed), keyOf(t, base, member, betaFeed)
	collectAs(t, base, dir, admin)

	id, count, linked := storedVacancy(t, dir, vacancy)
	if count != 1 {
		t.Fatalf("the catalogue holds %d vacancies for %s, want one", count, vacancy)
	}
	if want := sortedCopy([]string{alphaKey, betaKey}); !slices.Equal(linked, want) {
		t.Errorf("the vacancy is linked to %v after one run, want both sources that listed it %v", linked, want)
	}
	fromAdmin, fromMember := listAs(t, base, admin, ""), listAs(t, base, member, "")
	if fromAdmin.ids["Platform Engineer"] != id || fromMember.ids["Platform Engineer"] != id {
		t.Errorf("the vacancy in the Inbox: administrator %v, member %v, want vacancy %d in both", fromAdmin.ids, fromMember.ids, id)
	}
}
