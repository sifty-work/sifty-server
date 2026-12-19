package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
)

const (
	browserFlag      = "browser_collection"
	blockedSite      = "https://blockedboard.example"
	blockedList      = blockedSite + "/jobs/feed.xml"
	otherSite        = "https://careers.elsewhere.example"
	readInBrowser    = "Read in your browser"
	waitingForChrome = "Waiting for your browser: open Chrome with the Sifty extension"
	feedType         = "application/rss+xml"
)

type browserStand struct {
	t     *testing.T
	dir   string
	base  string
	log   *lockedBuffer
	clock *testClock
	admin *http.Cookie
	stop  func()
}

func startBrowserStand(t *testing.T, flagOn bool, pages ...recorded) *browserStand {
	t.Helper()
	s := &browserStand{t: t, dir: t.TempDir(), clock: clockedServe(t)}
	if err := os.WriteFile(filepath.Join(s.dir, "sifty.yaml"), []byte("collection:\n  auto: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	s.start(pages...)
	if flagOn {
		if text, status := callAs(t, s.base, s.admin, "PATCH", "/api/admin/flags/"+browserFlag, map[string]any{"global": true}); status != 204 {
			t.Fatalf("turning the %s flag on = %d %s, want 204", browserFlag, status, text)
		}
	}
	return s
}

func (s *browserStand) start(pages ...recorded) {
	s.t.Helper()
	s.log = &lockedBuffer{}
	port, cancel := startServerWithStderr(s.t, s.dir, true, s.log, "--replay", writeReplay(s.t, pages...))
	s.t.Cleanup(cancel)
	s.stop = cancel
	s.base = fmt.Sprintf("http://127.0.0.1:%d", port)
	s.admin = cookieOf(s.base)
}

func (s *browserStand) restart(pages ...recorded) {
	s.t.Helper()
	s.stop()
	s.start(pages...)
}

func (s *browserStand) collect(who *http.Cookie) {
	s.t.Helper()
	collectAs(s.t, s.base, s.dir, who)
}

func (s *browserStand) status(who *http.Cookie, address string) (text string, attention bool) {
	s.t.Helper()
	body, code := callAs(s.t, s.base, who, "GET", "/api/sources", nil)
	var out struct {
		Sources []struct {
			URL    string `json:"url"`
			Status *struct {
				Text      string `json:"text"`
				Attention bool   `json:"attention"`
			} `json:"status"`
		} `json:"sources"`
	}
	if code != 200 || json.Unmarshal([]byte(body), &out) != nil {
		s.t.Fatalf("GET /api/sources = %d %s, want 200", code, body)
	}
	for _, src := range out.Sources {
		if src.URL == address {
			if src.Status == nil {
				return "", false
			}
			return src.Status.Text, src.Status.Attention
		}
	}
	s.t.Fatalf("GET /api/sources does not list %s: %s", address, body)
	return "", false
}

func (s *browserStand) poll(who *http.Cookie, site string, within time.Duration) (map[string]any, bool) {
	s.t.Helper()
	deadline := time.Now().Add(within)
	for {
		left := int(time.Until(deadline).Round(time.Second) / time.Second)
		if left < 1 {
			return nil, false
		}
		path := fmt.Sprintf("/api/extension/tasks?wait=%d", left)
		if site != "" {
			path += "&sites=" + url.QueryEscape(site)
		}
		text, code := callAs(s.t, s.base, who, "GET", path, nil)
		switch code {
		case 204:
			continue
		case 200:
			var task map[string]any
			if err := json.Unmarshal([]byte(text), &task); err != nil {
				s.t.Fatalf("a task = %s: %v", text, err)
			}
			if task["type"] == "page" {
				return task, true
			}
		default:
			s.t.Fatalf("GET %s = %d %s, want a task or 204", path, code, text)
		}
	}
}

func (s *browserStand) pageTask(who *http.Cookie, site, when string) map[string]any {
	s.t.Helper()
	task, ok := s.poll(who, site, 15*time.Second)
	if !ok {
		s.t.Fatalf("%s: the holder's browser that allows %s was handed no page to read", when, site)
	}
	return task
}

func (s *browserStand) noPageTask(who *http.Cookie, site string, within time.Duration, when string) {
	s.t.Helper()
	if task, ok := s.poll(who, site, within); ok {
		s.t.Fatalf("%s: a browser was handed a page to read: %v", when, task)
	}
}

func (s *browserStand) answer(who *http.Cookie, task map[string]any, body map[string]any) (string, int) {
	s.t.Helper()
	return callAs(s.t, s.base, who, "POST", fmt.Sprintf("/api/extension/tasks/%v", task["id"]), body)
}

func (s *browserStand) mustAnswer(who *http.Cookie, task map[string]any, body map[string]any) {
	s.t.Helper()
	if text, code := s.answer(who, task, body); code < 200 || code > 299 {
		s.t.Fatalf("the browser's answer to the page %v = %d %s, want it accepted", task["url"], code, text)
	}
}

func (s *browserStand) moveToBrowser(roles ...string) {
	s.t.Helper()
	targetRoles(s.t, s.base, s.admin, roles...)
	mustAddSource(s.t, s.base, s.admin, blockedList)
	s.collect(s.admin)
	if text, _ := s.status(s.admin, blockedList); !strings.HasPrefix(text, readInBrowser) {
		s.t.Fatalf("after a run its site refused, the source's status = %q, want it to begin %q", text, readInBrowser)
	}
}

func (s *browserStand) vacancyText(who *http.Cookie, id int64) string {
	s.t.Helper()
	text, code := callAs(s.t, s.base, who, "GET", fmt.Sprintf("/api/vacancies/%d", id), nil)
	var view struct {
		Listing struct {
			HTML string `json:"html"`
		} `json:"listing"`
	}
	if code != 200 || json.Unmarshal([]byte(text), &view) != nil {
		s.t.Fatalf("GET /api/vacancies/%d = %d %s, want 200", id, code, text)
	}
	return view.Listing.HTML
}

func (s *browserStand) domainBlocks() int {
	s.t.Helper()
	d, err := db.Open(filepath.Join(s.dir, dbFileName), db.Migrations)
	if err != nil {
		s.t.Fatal(err)
	}
	defer d.Close()
	var n int
	if err := d.QueryRow(`SELECT COUNT(*) FROM domain_block`).Scan(&n); err != nil {
		s.t.Fatal(err)
	}
	return n
}

func rssItem(link, title, company, text string) string {
	item := "<item><title>" + title + "</title><link>" + link + "</link><company>" + company + "</company>"
	if text != "" {
		item += "<description>" + text + "</description>"
	}
	return item + "</item>"
}

func rssFeed(items ...string) string {
	return `<?xml version="1.0"?><rss version="2.0"><channel><title>Openings</title>` + strings.Join(items, "") + `</channel></rss>`
}

func listAnswer(task map[string]any, body string) map[string]any {
	return map[string]any{"status": 200, "contentType": feedType, "url": task["url"], "body": body}
}

func pageAnswer(task map[string]any, status int, body string) map[string]any {
	return map[string]any{"status": status, "contentType": "text/html; charset=utf-8", "url": task["url"], "body": body}
}

func vacancyHTML(title, company, sentence string) string {
	return "<html><head><title>" + title + " at " + company + "</title></head><body><main><h1>" + title + "</h1><p>" + sentence + "</p><p>We work in small groups, review every change together and ship a release every week.</p></main></body></html>"
}

func TestASourceWhoseSiteBlocksTheServerMovesToTheHoldersBrowser(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Platform Engineer")

	task := s.pageTask(s.admin, blockedSite, "after the run its site refused")
	if task["url"] != blockedList {
		t.Errorf("the first page handed to the holder's browser = %v, want the source's list %s", task["url"], blockedList)
	}
}

func TestABrowserReadSourceReturnsToTheServerOnceItsSiteLetsTheServerIn(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Platform Engineer")

	s.restart(recorded{url: blockedList, status: 200, contentType: feedType,
		body: rssFeed(rssItem(blockedSite+"/jobs/5", "Platform Engineer", "Acme", "Run the platform that every team builds on."))})
	s.collect(s.admin)

	if got := listAs(t, s.base, s.admin, ""); !slices.Contains(got.titles, "Platform Engineer") {
		t.Errorf("after the server read the source again the Inbox = %v, want the vacancy the server read", got.titles)
	}
	if text, _ := s.status(s.admin, blockedList); strings.HasPrefix(text, readInBrowser) || strings.Contains(text, waitingForChrome) {
		t.Errorf("after the server read the source again its status = %q, want it no longer read in the browser", text)
	}
	s.noPageTask(s.admin, blockedSite, 3*time.Second, "after the server read the source again")
}

func TestVacanciesReadInTheBrowserAreStoredOnceInTheSharedCatalogue(t *testing.T) {
	const openList = "https://openboard.example/jobs/feed.xml"
	const shared = "https://jobs.shared.example/roles/42"
	s := startBrowserStand(t, true,
		refusedPage(blockedList),
		recorded{url: openList, status: 200, contentType: feedType,
			body: rssFeed(rssItem(shared, "Platform Engineer", "Acme", "Run the platform that every team builds on."))})
	_, member := makeMember(t, s.base, s.dir, "grace", false)
	targetRoles(t, s.base, member, "Platform Engineer")
	mustAddSource(t, s.base, member, openList)
	s.moveToBrowser("Platform Engineer")

	task := s.pageTask(s.admin, blockedSite, "after the run its site refused")
	s.mustAnswer(s.admin, task, listAnswer(task, rssFeed(rssItem(shared, "Platform Engineer", "Acme", "Run the platform that every team builds on."))))

	var fromAdmin shownList
	waitFor(t, 15*time.Second, func() bool {
		fromAdmin = listAs(t, s.base, s.admin, "")
		return fromAdmin.ids["Platform Engineer"] != 0
	})
	fromMember := listAs(t, s.base, member, "")
	if fromMember.ids["Platform Engineer"] != fromAdmin.ids["Platform Engineer"] {
		t.Errorf("the vacancy in the Inbox: administrator %v, member %v, want the same stored vacancy in both", fromAdmin.ids, fromMember.ids)
	}
	d, err := db.Open(filepath.Join(s.dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var stored int
	d.QueryRow(`SELECT COUNT(*) FROM vacancy WHERE title = 'Platform Engineer'`).Scan(&stored)
	if stored != 1 {
		t.Errorf("the catalogue holds %d vacancies for %s, listed by a source the server read and one the browser read, want 1", stored, shared)
	}
}

func TestTheBrowserReadsTheListAndTheNewVacancyPagesOfItsOwnSite(t *testing.T) {
	const ownPage, otherPage = blockedSite + "/jobs/7", otherSite + "/jobs/8"
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Search Engineer", "Data Engineer")

	list := s.pageTask(s.admin, blockedSite, "after the run its site refused")
	s.mustAnswer(s.admin, list, listAnswer(list, rssFeed(
		rssItem(ownPage, "Search Engineer", "Initech", ""),
		rssItem(otherPage, "Data Engineer", "Globex", ""))))

	s.clock.Advance(7 * time.Second)
	page := s.pageTask(s.admin, blockedSite, "after the list named a new vacancy without text")
	if page["url"] != ownPage {
		t.Fatalf("the page handed after the list = %v, want the new vacancy's page %s", page["url"], ownPage)
	}
	s.mustAnswer(s.admin, page, pageAnswer(page, 200, vacancyHTML("Search Engineer", "Initech", "Tend the quiet indexes of Initech with a patient team.")))

	waitFor(t, 15*time.Second, func() bool { return strings.Contains(s.log.String(), "not recorded "+otherPage) })
	s.clock.Advance(7 * time.Second)
	s.noPageTask(s.admin, otherSite, 3*time.Second, "for a vacancy page on another site")

	var id int64
	waitFor(t, 15*time.Second, func() bool {
		id = listAs(t, s.base, s.admin, "").ids["Search Engineer"]
		return id != 0
	})
	if got := s.vacancyText(s.admin, id); !strings.Contains(got, "Tend the quiet indexes of Initech") {
		t.Errorf("the vacancy's text = %q, want the page the browser read", got)
	}
}

func TestOnlyTheBrowserOfAnAccountHoldingTheSourceEnabledReadsIt(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	_, paused := makeMember(t, s.base, s.dir, "grace", false)
	_, stranger := makeMember(t, s.base, s.dir, "hedy", false)
	mustAddSource(t, s.base, paused, blockedList)
	switchSource(t, s.base, paused, blockedList, false)
	s.moveToBrowser("Platform Engineer")

	s.noPageTask(paused, blockedSite, 2*time.Second, "a browser of an account holding the source switched off")
	s.noPageTask(stranger, blockedSite, 2*time.Second, "a browser of an account without the source")
	s.noPageTask(s.admin, "", 2*time.Second, "the holder's browser that allows no site")
	s.noPageTask(s.admin, otherSite, 2*time.Second, "the holder's browser that allows only another site")

	task := s.pageTask(s.admin, blockedSite, "the holder's browser that allows the site")
	answer := listAnswer(task, rssFeed(rssItem(blockedSite+"/jobs/5", "Platform Engineer", "Acme", "Run the platform that every team builds on.")))
	for name, who := range map[string]*http.Cookie{"switched off": paused, "without the source": stranger} {
		if text, code := s.answer(who, task, answer); code != 404 {
			t.Errorf("the answer of an account %s to the holder's page = %d %s, want 404", name, code, text)
		}
	}
	s.mustAnswer(s.admin, task, answer)
}

func TestTheSourceSaysItWaitsForTheBrowserWhileNoHoldersChromeIsOpen(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Platform Engineer")

	if text, _ := s.status(s.admin, blockedList); !strings.Contains(text, waitingForChrome) {
		t.Errorf("with no holder's browser open the status = %q, want it to add %q", text, waitingForChrome)
	}
	s.pageTask(s.admin, blockedSite, "a holder's browser opens")
	if text, _ := s.status(s.admin, blockedList); !strings.HasPrefix(text, readInBrowser) || strings.Contains(text, waitingForChrome) {
		t.Errorf("right after the holder's browser asked for work the status = %q, want %q without %q", text, readInBrowser, waitingForChrome)
	}
	s.clock.Advance(61 * time.Second)
	if text, _ := s.status(s.admin, blockedList); !strings.Contains(text, waitingForChrome) {
		t.Errorf("a minute after the holder's browser last asked for work the status = %q, want it to add %q", text, waitingForChrome)
	}
}

func TestABrowserReadSourceIsReadAgainBetweenThreeAndSixHoursLater(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Platform Engineer")

	task := s.pageTask(s.admin, blockedSite, "after the run its site refused")
	s.mustAnswer(s.admin, task, listAnswer(task, rssFeed(rssItem(blockedSite+"/jobs/5", "Platform Engineer", "Acme", "Run the platform that every team builds on."))))

	s.clock.Advance(2*time.Hour + 59*time.Minute)
	s.noPageTask(s.admin, blockedSite, 3*time.Second, "2 h 59 min after the browser read the source")
	s.clock.Advance(3*time.Hour + time.Minute)
	again := s.pageTask(s.admin, blockedSite, "6 h after the browser read the source")
	if again["url"] != blockedList {
		t.Errorf("the page handed 6 h after the read = %v, want the source's list %s", again["url"], blockedList)
	}
}

func TestCollectJobsAndAShortIntervalDoNotReadABrowserSourceSooner(t *testing.T) {
	const openSource = "https://openboard.example/jobs"
	s := startBrowserStand(t, true, refusedPage(blockedList))
	mustAddSource(t, s.base, s.admin, openSource)
	s.moveToBrowser("Platform Engineer")

	task := s.pageTask(s.admin, blockedSite, "after the run its site refused")
	s.mustAnswer(s.admin, task, listAnswer(task, rssFeed(rssItem(blockedSite+"/jobs/5", "Platform Engineer", "Acme", "Run the platform that every team builds on."))))

	if text, code := callAs(t, s.base, s.admin, "PUT", "/api/sources/schedule", map[string]any{"auto": true, "interval": "1h", "max_age_months": nil}); code != 200 {
		t.Fatalf("setting a 1 h collection interval = %d %s, want 200", code, text)
	}
	s.clock.Advance(time.Hour)
	fetches := func() int { return strings.Count(s.log.String(), "not recorded "+openSource) }
	before := fetches()
	s.collect(s.admin)
	if fetches() == before {
		t.Fatalf("a run started by Collect jobs did not read %s, a source the server reads", openSource)
	}
	s.noPageTask(s.admin, blockedSite, 3*time.Second, "an hour after the browser read, after Collect jobs with a 1 h interval")
}

func TestTheBrowserReadsOnePageOfASiteAtATimeAndWaitsWhenTheSiteAsks(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Search Engineer")

	list := s.pageTask(s.admin, blockedSite, "after the run its site refused")
	var items []string
	for n := 1; n <= 3; n++ {
		items = append(items, rssItem(fmt.Sprintf("%s/jobs/%d", blockedSite, n), "Search Engineer", fmt.Sprintf("Initech %d", n), ""))
	}
	s.mustAnswer(s.admin, list, listAnswer(list, rssFeed(items...)))
	s.noPageTask(s.admin, blockedSite, time.Second, "right after the list was answered")
	s.clock.Advance(2900 * time.Millisecond)
	s.noPageTask(s.admin, blockedSite, time.Second, "2.9 s after the list was answered")

	s.clock.Advance(3100 * time.Millisecond)
	first := s.pageTask(s.admin, blockedSite, "6 s after the list was answered")
	s.clock.Advance(10 * time.Second)
	s.noPageTask(s.admin, blockedSite, 2*time.Second, "while the first page of the site is unanswered")
	s.mustAnswer(s.admin, first, pageAnswer(first, 200, vacancyHTML("Search Engineer", "Initech 1", "Tend the quiet indexes of Initech with a patient team.")))

	s.noPageTask(s.admin, blockedSite, time.Second, "right after the first page was answered")
	s.clock.Advance(2900 * time.Millisecond)
	s.noPageTask(s.admin, blockedSite, time.Second, "2.9 s after the first page was answered")
	s.clock.Advance(3100 * time.Millisecond)
	second := s.pageTask(s.admin, blockedSite, "6 s after the first page was answered")
	s.mustAnswer(s.admin, second, map[string]any{"status": 429, "contentType": "text/plain", "url": second["url"], "retryAfter": "120", "body": "Too many requests"})

	s.clock.Advance(119 * time.Second)
	s.noPageTask(s.admin, blockedSite, 2*time.Second, "119 s after the site asked to wait 120 s")
	s.clock.Advance(7 * time.Second)
	s.pageTask(s.admin, blockedSite, "126 s after the site asked to wait 120 s")
	if n := s.domainBlocks(); n != 0 {
		t.Errorf("after the site asked the browser to wait the server holds %d blocked domains, want none: the server's own reading is unchanged", n)
	}
}

func TestABrowserReadThatFailsShowsTheErrorAndCountsForAttention(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Platform Engineer")

	shown := func(when, want string) {
		t.Helper()
		text, _ := s.status(s.admin, blockedList)
		if !strings.HasPrefix(text, readInBrowser) || !strings.Contains(text, want) || strings.Contains(text, "No vacancies") || strings.Contains(text, "Last success") {
			t.Errorf("%s the status = %q, want %q followed by %q", when, text, readInBrowser, want)
		}
	}
	task := s.pageTask(s.admin, blockedSite, "the first browser read")
	s.mustAnswer(s.admin, task, map[string]any{"failure": "failed"})
	waitFor(t, 10*time.Second, func() bool {
		text, _ := s.status(s.admin, blockedList)
		return strings.Contains(text, "Site not answering")
	})
	shown("after the browser could not read the list", "Site not answering")

	for read := 2; read <= 3; read++ {
		s.clock.Advance(6 * time.Hour)
		task := s.pageTask(s.admin, blockedSite, fmt.Sprintf("browser read %d", read))
		s.mustAnswer(s.admin, task, pageAnswer(task, 403, "<html><body>Forbidden</body></html>"))
	}
	waitFor(t, 10*time.Second, func() bool {
		_, attention := s.status(s.admin, blockedList)
		return attention
	})
	shown("after the site refused the browser", "Blocked by site")
	text, code := callAs(t, s.base, s.admin, "GET", "/api/status", nil)
	var out struct {
		Attention *struct {
			Text string `json:"text"`
		} `json:"attention"`
	}
	json.Unmarshal([]byte(text), &out)
	if code != 200 || out.Attention == nil || out.Attention.Text != "1 source needs attention" {
		t.Errorf("after three failed browser reads GET /api/status = %d %s, want attention %q", code, text, "1 source needs attention")
	}
}

func TestALargePageFromTheBrowserIsAcceptedAndAnOversizedOneRefused(t *testing.T) {
	s := startBrowserStand(t, true, refusedPage(blockedList))
	s.moveToBrowser("Platform Engineer")

	task := s.pageTask(s.admin, blockedSite, "after the run its site refused")
	feed := func(size int) string {
		return rssFeed(rssItem(blockedSite+"/jobs/5", "Platform Engineer", "Acme", "Run the platform that every team builds on.")) + "<!-- " + strings.Repeat("x", size) + " -->"
	}
	if text, code := s.answer(s.admin, task, listAnswer(task, feed(9<<20))); code != 413 {
		t.Errorf("a 9 MB page from the browser = %d %s, want 413", code, text)
	}
	s.mustAnswer(s.admin, task, listAnswer(task, feed(5<<20)))
	waitFor(t, 15*time.Second, func() bool {
		return slices.Contains(listAs(t, s.base, s.admin, "").titles, "Platform Engineer")
	})
}

func TestWithTheFlagOffABlockedSourceStaysBlockedBySite(t *testing.T) {
	s := startBrowserStand(t, false, refusedPage(blockedList))
	text, code := callAs(t, s.base, s.admin, "GET", "/api/admin/flags", nil)
	var states struct{ Flags []features.FlagState }
	json.Unmarshal([]byte(text), &states)
	i := slices.IndexFunc(states.Flags, func(f features.FlagState) bool { return f.Name == browserFlag })
	if code != 200 || i < 0 || states.Flags[i].Default || states.Flags[i].Global {
		t.Fatalf("GET /api/admin/flags = %d %s, want %s listed and off by default", code, text, browserFlag)
	}

	targetRoles(t, s.base, s.admin, "Platform Engineer")
	mustAddSource(t, s.base, s.admin, blockedList)
	s.collect(s.admin)
	if got, _ := s.status(s.admin, blockedList); !strings.HasPrefix(got, "Blocked by site") {
		t.Errorf("with the flag off the status after a refused run = %q, want it to begin %q", got, "Blocked by site")
	}
	s.noPageTask(s.admin, blockedSite, 3*time.Second, "with the flag off")
}

func TestTheExtensionReadsAPageAsAVisitorOnlyForASiteTheUserAllowed(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatalf("node runs the extension's worker for this check and is not installed: %v", err)
	}
	ext, err := filepath.Abs(filepath.Join("..", "..", "extension"))
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "page-task.test.js")
	if err := os.WriteFile(script, []byte(pageTaskScript), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "--test", "--test-reporter=tap", script)
	cmd.Env = append(os.Environ(), "SIFTY_EXTENSION="+ext)
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "# pass 1") || !strings.Contains(string(out), "# fail 0") {
		t.Fatalf("the extension's worker with a page task for one allowed site: %v\n%s", err, out)
	}
}

const pageTaskScript = `const { test } = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');
const { webcrypto } = require('node:crypto');

const dir = process.env.SIFTY_EXTENSION;
const manifest = JSON.parse(fs.readFileSync(path.join(dir, 'manifest.json'), 'utf8'));
const home = 'http://localhost:5173';
const second = 'http://127.0.0.1:7300';
const board = 'https://jobs.board.example';
const feedBody = '<rss><channel><item><title>Platform Engineer</title><link>https://jobs.board.example/jobs/1</link></item></channel></rss>';

const storageArea = (initial) => {
  const data = structuredClone(initial);
  return {
    get: async (keys) => {
      if (keys === null || keys === undefined) return structuredClone(data);
      if (typeof keys === 'string') return keys in data ? { [keys]: structuredClone(data[keys]) } : {};
      if (Array.isArray(keys)) return Object.fromEntries(keys.filter((k) => k in data).map((k) => [k, structuredClone(data[k])]));
      return Object.fromEntries(Object.entries(keys).map(([k, d]) => [k, k in data ? structuredClone(data[k]) : d]));
    },
    set: async (values) => { Object.assign(data, structuredClone(values)); },
    remove: async (keys) => { for (const k of [].concat(keys)) delete data[k]; },
  };
};

const event = (list) => ({ addListener: (f) => list.push(f), removeListener: (f) => { const i = list.indexOf(f); if (i >= 0) list.splice(i, 1); }, hasListener: (f) => list.includes(f) });

const stub = () => new Proxy(function () {}, {
  get: (target, name) => {
    if (name === 'then') return undefined;
    if (name === 'addListener' || name === 'removeListener') return () => {};
    if (!(name in target)) target[name] = stub();
    return target[name];
  },
  apply: () => Promise.resolve(undefined),
});

const withStubs = (real) => new Proxy(real, {
  get: (target, name) => {
    if (name in target) {
      const value = target[name];
      return value && typeof value === 'object' && !Array.isArray(value) && Object.getPrototypeOf(value) === Object.prototype ? withStubs(value) : value;
    }
    if (typeof name === 'symbol' || name === 'then') return undefined;
    target[name] = stub();
    return target[name];
  },
});

const covers = (pattern, origin) => {
  const found = /^(\*|https?):\/\/([^/]+)\/\*$/.exec(pattern);
  if (!found) return false;
  const u = new URL(origin.replace(/\/\*$/, '/'));
  const scheme = found[1] === '*' ? ['http:', 'https:'] : [found[1] + ':'];
  const host = found[2];
  const hostOk = host === '*' || host === u.host || (host.startsWith('*.') && (u.host === host.slice(2) || u.host.endsWith(host.slice(1))));
  return scheme.includes(u.protocol) && hostOk;
};

test('a page task is read as a visitor only for a site the user allowed and answered only to the Sifty that handed it', async () => {
  const allowed = [board + '/*'];
  const granted = () => [...manifest.host_permissions, ...allowed];
  const queue = [
    { id: 'p1', type: 'page', url: board + '/feed.xml' },
    { id: 'p2', type: 'page', url: 'https://other.example/jobs/feed.xml' },
    { id: 'p3', type: 'page', url: 'http://jobs.board.example/feed.xml' },
    { id: 'p4', type: 'page', url: 'https://user:secret@jobs.board.example/feed.xml' },
  ];
  const sent = [];
  const alarms = [];
  const onAlarm = [];
  const answer = (status, body, headers = {}, url = '') => {
    const text = typeof body === 'string' ? body : JSON.stringify(body);
    return {
      ok: status >= 200 && status < 300, status, url, redirected: false, headers: new Headers(headers),
      text: async () => text, json: async () => JSON.parse(text), arrayBuffer: async () => new TextEncoder().encode(text).buffer,
      blob: async () => new Blob([text]), clone() { return answer(status, body, headers, url); },
    };
  };
  const fetchAny = async (input, init = {}) => {
    const url = typeof input === 'string' ? input : input.url;
    sent.push({ url, init: init || {} });
    const method = ((init && init.method) || 'GET').toUpperCase();
    const u = new URL(url);
    if (u.origin === home && u.pathname === '/api/extension/tasks' && method === 'GET') return queue.length ? answer(200, queue.shift(), { 'Content-Type': 'application/json' }) : answer(204, '');
    if (u.origin === second && u.pathname === '/api/extension/tasks' && method === 'GET') return answer(204, '');
    if (u.origin === home || u.origin === second) return answer(200, {}, { 'Content-Type': 'application/json' });
    if (url === board + '/feed.xml') return answer(200, feedBody, { 'Content-Type': 'application/rss+xml', 'Retry-After': '30' }, url);
    return answer(404, 'Not found', { 'Content-Type': 'text/plain' }, url);
  };
  const chrome = withStubs({
    runtime: { id: 'sifty-test', getManifest: () => manifest, getURL: (f) => 'chrome-extension://sifty-test/' + f, getPlatformInfo: async () => ({}), onMessage: event([]), onMessageExternal: event([]), onInstalled: event([]), onStartup: event([]) },
    alarms: { create: (name, info) => { alarms.push([name, info]); }, get: async (name) => { const a = alarms.find(([n]) => n === name); return a ? { name, ...a[1] } : undefined; }, getAll: async () => alarms.map(([name, info]) => ({ name, ...info })), clear: async () => true, onAlarm: event(onAlarm) },
    permissions: {
      getAll: async () => ({ origins: granted(), permissions: manifest.permissions }),
      contains: async (query) => (query.origins || []).every((o) => granted().some((p) => p === o || covers(p, o))),
      request: async () => false,
      onAdded: event([]),
      onRemoved: event([]),
    },
    storage: { local: storageArea({ addresses: [home, second] }), session: storageArea({}), sync: storageArea({}) },
  });
  const ctx = vm.createContext({
    chrome, URL, URLSearchParams, Headers, Blob, setTimeout, clearTimeout, setInterval, clearInterval, AbortController, AbortSignal, TextEncoder, TextDecoder,
    crypto: webcrypto, btoa, atob, Uint8Array, console, fetch: fetchAny, structuredClone,
    importScripts: (...files) => files.forEach((f) => vm.runInContext(fs.readFileSync(path.join(dir, f), 'utf8'), ctx)),
  });
  ctx.self = ctx;
  ctx.globalThis = ctx;
  vm.runInContext(fs.readFileSync(path.join(dir, 'worker.js'), 'utf8'), ctx);

  const posted = () => sent.filter((r) => (r.init.method || 'GET').toUpperCase() === 'POST' && /\/api\/extension\/tasks\/[^/]+$/.test(r.url));
  const settle = () => new Promise((r) => setTimeout(r, 5));
  const end = Date.now() + 5000;
  let fired = 0;
  while (posted().length < 4) {
    if (Date.now() > end) break;
    for (; fired < alarms.length; fired++) for (const f of [...onAlarm]) f({ name: alarms[fired][0], scheduledTime: Date.now() });
    await settle();
  }
  assert.ok(alarms.length > 0, 'with no key saved and a site allowed, the extension keeps polling Sifty: no alarm was created');
  assert.equal(posted().length, 4, 'four answers posted to Sifty, got ' + JSON.stringify(sent.map((r) => r.url)));

  for (const r of posted()) assert.ok(r.url.startsWith(home + '/api/extension/tasks/'), 'an answer went to ' + r.url + ', not to the Sifty that handed the task');
  const answers = Object.fromEntries(posted().map((r) => [decodeURIComponent(r.url.split('/').pop()), JSON.parse(r.init.body)]));
  const first = answers.p1 || {};
  assert.deepEqual(Object.keys(first).sort(), ['body', 'contentType', 'retryAfter', 'status', 'url']);
  assert.deepEqual([first.status, first.contentType, first.url, String(first.retryAfter), first.body], [200, 'application/rss+xml', board + '/feed.xml', '30', feedBody]);
  for (const id of ['p2', 'p3', 'p4']) assert.deepEqual(answers[id], { failure: 'failed' }, id);

  const elsewhere = sent.filter((r) => { const o = new URL(r.url).origin; return o !== home && o !== second; });
  assert.deepEqual(elsewhere.map((r) => r.url), [board + '/feed.xml'], 'only the allowed site is fetched, once');
  const init = elsewhere[0].init;
  assert.equal(init.credentials, 'omit', 'the page is fetched without the user\'s cookies');
  assert.ok(init.headers === undefined || Object.keys(init.headers).length === 0, 'the page is fetched with no headers: ' + JSON.stringify(init.headers));

  const polls = sent.filter((r) => new URL(r.url).pathname === '/api/extension/tasks' && (r.init.method || 'GET').toUpperCase() === 'GET');
  assert.ok(polls.some((r) => new URL(r.url).origin === home), 'the Sifty address was polled');
  for (const r of polls) assert.deepEqual(new URL(r.url).searchParams.getAll('sites'), [board], 'the poll ' + r.url + ' names only the allowed site');
});
`
