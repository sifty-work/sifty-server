package locate_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/source"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

type boards struct{}

func (boards) Jobs(context.Context, string, string) ([]locate.Job, error) { return nil, nil }
func (boards) Posting(raw string) (string, string, bool)                  { return source.Posting(raw) }
func (boards) Norm(s string) string                                       { return strings.TrimSpace(listing.FTSNorm(s)) }
func (boards) Canonical(raw string) (string, error)                       { return listing.Canonical(raw) }
func (boards) Role(host string) string                                    { return source.Role(host) }
func (boards) HostJob(context.Context, string) (string, error)            { return "", fetch.ErrNotFound }
func (boards) Links(body []byte, base string) (string, []string, string) {
	return source.PageLinks(body, base)
}

func page(final, title, body string) fetchtest.MapEntry {
	return fetchtest.MapEntry{Response: fetch.Response{URL: final, Status: 200, Body: []byte("<html><head><title>" + title + "</title></head><body>" + body + "</body></html>")}}
}

func finder(t *testing.T, web *fetchtest.Map) locate.Finder {
	return locate.Finder{Fetcher: web, Boards: boards{}, Check: func(context.Context, string, int64) error {
		t.Error("a web search was counted")
		return nil
	}}
}

func TestFromListingTriesApplyAddressThenOwnLink(t *testing.T) {
	const (
		own      = "https://jobs.boardsample.example/listing/9"
		recruit  = "https://acme.recruitee.com/o/platform-engineer"
		comeet   = "https://hire.comeetlike.example/co/fernhill/AB.123/platform-engineer"
		linkedIn = "https://www.linkedin.com/jobs/view/12345"
		otherATS = "https://boards.greenhouse.io/otherco/jobs/999"
	)
	for _, c := range []struct {
		name, apply string
		pages       map[string]fetchtest.MapEntry
		want        string
		wantTried   []string
	}{
		{"a Recruitee address titled with the job", recruit, map[string]fetchtest.MapEntry{recruit: page(recruit, "Platform Engineer - Acme", "")}, recruit, nil},
		{"a host with no site description titled with the job", comeet, map[string]fetchtest.MapEntry{comeet: page(comeet, "Platform Engineer", "")}, comeet, nil},
		{"the same host with a longer title, the own link next", comeet, map[string]fetchtest.MapEntry{comeet: page(comeet, "Senior Platform Engineer", ""), own: page(own, "Listing", "")}, "", []string{comeet, own}},
		{"the same host with another title, the own link next", comeet, map[string]fetchtest.MapEntry{comeet: page(comeet, "Office Manager", ""), own: page(own, "Listing", "")}, "", []string{comeet, own}},
		{"an aggregator's address with the job's title", linkedIn, map[string]fetchtest.MapEntry{linkedIn: page(linkedIn, "Platform Engineer", ""), own: page(own, "Listing", "")}, "", []string{linkedIn, own}},
		{"no stored address, the listing page shows an Apply link, and the page would itself be accepted", "", map[string]fetchtest.MapEntry{
			own:    page("https://boards.greenhouse.io/fernhill/jobs/4001", "Listing", `<a href="`+comeet+`">Apply now</a>`),
			comeet: page(comeet, "Platform Engineer", ""),
		}, comeet, nil},
		{"no stored address, the page links an applicant tracking system vacancy of another company", "", map[string]fetchtest.MapEntry{
			own:      page(own, "Listing", `<a href="`+otherATS+`">Open role</a>`),
			otherATS: page(otherATS, "Platform Engineer at Otherco", ""),
		}, "", nil},
		{"no stored address, the Apply link leads to another title, the page itself is accepted", "", map[string]fetchtest.MapEntry{
			own:    page("https://boards.greenhouse.io/fernhill/jobs/4001", "Listing", `<a href="`+comeet+`">Apply now</a>`),
			comeet: page(comeet, "Office Manager", ""),
		}, "https://boards.greenhouse.io/fernhill/jobs/4001", nil},
	} {
		web := fetchtest.NewMap()
		for u, e := range c.pages {
			web.Set(u, e)
		}
		link, err := finder(t, web).Locate(context.Background(), locate.Vacancy{Title: "Platform Engineer", Company: "Fernhill Labs", URL: own, ApplyURL: c.apply}, false)
		if err != nil || link.URL != c.want || (c.want != "" && link.Way != locate.WayListing) {
			t.Errorf("%s: link %+v (%v), want address %q", c.name, link, err, c.want)
		}
		tried := slices.DeleteFunc(web.Requests(), func(r string) bool { return strings.HasPrefix(r, wikidataAPI) })
		if c.wantTried != nil && !slices.Equal(tried, c.wantTried) {
			t.Errorf("%s: requests %v, want %v", c.name, tried, c.wantTried)
		}
	}
}

func TestApplyAddressFetchErrorRetries(t *testing.T) {
	const (
		own   = "https://jobs.boardsample.example/listing/9"
		apply = "https://hire.comeetlike.example/co/fernhill/AB.123/platform-engineer"
		found = "https://boards.greenhouse.io/fernhill/jobs/4001"
	)
	v := locate.Vacancy{Title: "Platform Engineer", Company: "Fernhill Labs", URL: own, ApplyURL: apply}
	for _, c := range []struct {
		name     string
		ownPage  fetchtest.MapEntry
		wantURL  string
		wantFail bool
	}{
		{"the own link finds nothing", page(own, "Listing", ""), "", true},
		{"the own link finds a page", page(found, "Listing", ""), found, false},
	} {
		web := fetchtest.NewMap()
		web.Set(apply, fetchtest.MapEntry{Err: errors.New("timeout")})
		web.Set(own, c.ownPage)
		link, err := finder(t, web).Locate(context.Background(), v, false)
		if link.URL != c.wantURL || c.wantFail && err == nil {
			t.Errorf("%s: link %+v, error %v; want address %q and an error %v", c.name, link, err, c.wantURL, c.wantFail)
		}
	}
}

func TestFromListingAcceptsTheCompanysOwnFinalPage(t *testing.T) {
	const own = "https://careers.fernhilllabs.example/jobs/platform-engineer"
	page := func(title string) fetchtest.MapEntry {
		return fetchtest.MapEntry{Response: fetch.Response{URL: own, Status: 200, Body: []byte("<html><head><title>" + title + "</title></head></html>")}}
	}
	const aggregator = "https://jobs.example.com/listing/9"
	for _, c := range []struct {
		name, listing string
		entry         fetchtest.MapEntry
		want          string
	}{
		{"the company's own page titled with the job", aggregator, page("Platform Engineer"), own},
		{"tracking parameters on the final address", aggregator, fetchtest.MapEntry{Response: fetch.Response{URL: own + "?utm_source=x&ref=y", Status: 200, Body: []byte("<title>Platform Engineer</title>")}}, own},
		{"a title longer than the job's", aggregator, page("Platform Engineer Applications open"), ""},
		{"a page of another aggregator", aggregator, fetchtest.MapEntry{Response: fetch.Response{URL: "https://jobs.shortlisted.example/fernhill/platform-engineer", Status: 200, Body: []byte("<title>Platform Engineer</title>")}}, ""},
	} {
		web := fetchtest.NewMap()
		web.Set(c.listing, c.entry)
		finder := locate.Finder{Fetcher: web, Boards: boards{}, Check: func(context.Context, string, int64) error {
			t.Errorf("%s: a web search was counted", c.name)
			return nil
		}}
		link, err := finder.Locate(context.Background(), locate.Vacancy{Title: "Platform Engineer", Company: "Fernhill Labs", URL: c.listing}, false)
		if err != nil || link.URL != c.want || (c.want != "" && link.Way != locate.WayListing) {
			t.Errorf("%s: link %+v (%v), want address %q", c.name, link, err, c.want)
		}
	}
}

func TestFindVacancyByPostingIdentity(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	for id, address := range map[int]string{1: "https://boards.greenhouse.io/fernhill/jobs/4001", 2: "https://boards.greenhouse.io/northwind/jobs/4002"} {
		if _, err := database.Exec(`INSERT INTO vacancy (id, identity, title, company, url, apply_url, first_seen, last_seen) VALUES (?, ?, 'Platform Engineer', 'Fernhill Labs', ?, '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`, id, address, address); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct {
		name, page string
		want       []int64
	}{
		{"the same posting on another Greenhouse host", "https://job-boards.greenhouse.io/fernhill/jobs/4001", []int64{1}},
		{"another job of the same board", "https://job-boards.greenhouse.io/fernhill/jobs/4002", nil},
		{"the same job number on another board", "https://job-boards.greenhouse.io/northwind/jobs/4001", nil},
	} {
		found, err := locate.FindVacancy(context.Background(), database, testCatalogue{database}, listing.Canonical, source.Posting, c.page, "")
		var ids []int64
		for _, v := range found {
			ids = append(ids, v.ID)
		}
		if err != nil || !slices.Equal(ids, c.want) {
			t.Errorf("%s: found %v (%v), want %v", c.name, ids, err, c.want)
		}
	}
}

func hnItem(post string) fetchtest.MapEntry {
	const item = "https://news.ycombinator.com/item?id=1001"
	return page(item, "Fernhill Labs is hiring | Hacker News", `<center><table id="hnmain"><tr><td>
<span class="pagetop"><a href="https://news.ycombinator.com/news">Hacker News</a> | <a href="https://careers.fernhilllabs.example/jobs/navigation-page">jobs</a></span>
<table class="fatitem"><tr class="athing"><td class="default"><div class="comment"><span class="commtext c00">`+post+`</span></div></td></tr></table>
<table class="comment-tree"><tr class="athing comtr"><td class="default"><div class="comment"><span class="commtext c00">Is it still open? <a href="https://careers.fernhilllabs.example/jobs/reply-page">https://careers.fernhilllabs.example/jobs/reply-page</a> jobs@fernhilllabs.example <a href="https://boards.greenhouse.io/otherco/jobs/999">another role</a></span></div></td></tr></table>
</td></tr></table></center>`)
}

func TestListingTextLinksAndEmail(t *testing.T) {
	const (
		item   = "https://news.ycombinator.com/item?id=1001"
		job    = "https://careers.fernhilllabs.example/jobs/platform-engineer"
		other  = "https://careers.othercompany.example/jobs/platform-engineer"
		reply  = "https://careers.fernhilllabs.example/jobs/reply-page"
		nav    = "https://careers.fernhilllabs.example/jobs/navigation-page"
		jobs   = "https://www.linkedin.com/jobs/view/12345"
		cutJob = `<a href="` + job + `?ref=hn" rel="nofollow">https://careers.fernhilllabs.example/jobs/platfo...</a>`
	)
	for _, c := range []struct {
		name, post string
		pages      map[string]fetchtest.MapEntry
		want       locate.Link
	}{
		{"the job's page on the company's own domain, shown cut", `Fernhill Labs is hiring a Platform Engineer. ` + cutJob,
			map[string]fetchtest.MapEntry{job + "?ref=hn": page(job, "Platform Engineer | Fernhill Labs", "")},
			locate.Link{URL: job, System: "site", Way: locate.WayText}},
		{"only an e-mail address on the company's domain", `Fernhill Labs is hiring a Platform Engineer. Write to jobs@fernhilllabs.example`, nil,
			locate.Link{Email: "jobs@fernhilllabs.example"}},
		{"another company's page with this job's title and an aggregator's page", `Fernhill Labs is hiring a Platform Engineer. <a href="` + other + `">` + other + `</a> <a href="` + jobs + `">` + jobs + `</a>`,
			map[string]fetchtest.MapEntry{other: page(other, "Platform Engineer", ""), jobs: page(jobs, "Platform Engineer", "")},
			locate.Link{}},
		{"an e-mail address on another domain", `Fernhill Labs is hiring a Platform Engineer. Write to jobs@othercompany.example`, nil, locate.Link{}},
	} {
		web := fetchtest.NewMap()
		web.Set(item, hnItem(c.post))
		web.Set("https://boards.greenhouse.io/otherco/jobs/999", page("https://boards.greenhouse.io/otherco/jobs/999", "Platform Engineer at Otherco", ""))
		for u, e := range c.pages {
			web.Set(u, e)
		}
		link, err := finder(t, web).Locate(context.Background(), locate.Vacancy{Title: "Platform Engineer", Company: "Fernhill Labs", URL: item}, false)
		if err != nil || link != c.want {
			t.Errorf("%s: link %+v (%v), want %+v", c.name, link, err, c.want)
		}
		for _, r := range web.Requests() {
			if r == reply || r == nav || r == jobs {
				t.Errorf("%s: %s was requested", c.name, r)
			}
		}
	}
}

type anyPosting struct{ boards }

func (anyPosting) Posting(raw string) (string, string, bool) {
	return "test", raw, !strings.Contains(raw, "boardsample")
}

type browserResults []websearch.Result

func (b browserResults) Search(_ context.Context, q string) ([]websearch.Result, string, error) {
	if !strings.HasPrefix(q, `"`) {
		return nil, "", nil
	}
	return b, "", nil
}

func TestBrowserSearchResultsGoThroughGuardedFetch(t *testing.T) {
	const (
		job      = "https://careers.fernhilllabs.example/jobs/platform-engineer"
		eleventh = "https://careers.fernhilllabs.example/jobs/eleventh"
	)
	titled := func(address string) websearch.Result {
		return websearch.Result{Title: "Platform Engineer at Fernhill Labs", URL: address}
	}
	var tenOthers []websearch.Result
	for i := 0; i < 10; i++ {
		tenOthers = append(tenOthers, websearch.Result{Title: "Office Manager at Fernhill Labs", URL: fmt.Sprintf("https://careers.fernhilllabs.example/jobs/other-%d", i)})
	}
	for _, c := range []struct {
		name      string
		results   []websearch.Result
		pages     map[string]fetchtest.MapEntry
		requested string
		never     []string
		want      locate.Link
	}{
		{"private, loopback, link-local and non-web addresses are dropped before any request",
			[]websearch.Result{titled("http://10.0.0.5/jobs/platform-engineer"), titled("http://127.0.0.1/jobs/platform-engineer"), titled("http://169.254.1.1/jobs/platform-engineer"), titled("ftp://careers.fernhilllabs.example/jobs/platform-engineer"), titled(job)},
			map[string]fetchtest.MapEntry{job: page(job, "Platform Engineer | Fernhill Labs", "")}, job,
			[]string{"http://10.0.0.5/jobs/platform-engineer", "http://127.0.0.1/jobs/platform-engineer", "http://169.254.1.1/jobs/platform-engineer", "ftp://careers.fernhilllabs.example/jobs/platform-engineer"},
			locate.Link{URL: job, System: "test", Way: locate.WayWeb}},
		{"a result past the tenth is never used", append(tenOthers, titled(eleventh)),
			map[string]fetchtest.MapEntry{eleventh: page(eleventh, "Platform Engineer | Fernhill Labs", "")}, "", []string{eleventh}, locate.Link{}},
		{"a chosen page that turns out to be another job is not kept", []websearch.Result{titled(job)},
			map[string]fetchtest.MapEntry{job: page(job, "Office Manager | Fernhill Labs", "")}, job, nil, locate.Link{}},
	} {
		web := fetchtest.NewMap()
		for u, e := range c.pages {
			web.Set(u, e)
		}
		chooser := &models.FakeModel{}
		for i := 0; i < 3; i++ {
			chooser.AddReply(models.Response{Text: `{"choice":1}`})
		}
		f := finder(t, web)
		f.Boards = anyPosting{}
		f.Model = func(string, string, ...int64) models.Model { return chooser }
		f.Search = func(context.Context, string, int64, int64) (websearch.WebSearch, bool, error) {
			return browserResults(c.results), true, nil
		}
		link, err := f.Locate(context.Background(), locate.Vacancy{Title: "Platform Engineer", Company: "Fernhill Labs", URL: "https://jobs.boardsample.example/view/1"}, true)
		if err != nil || link != c.want {
			t.Errorf("%s: link %+v (%v), want %+v", c.name, link, err, c.want)
		}
		requests := web.Requests()
		if c.requested != "" && !slices.Contains(requests, c.requested) {
			t.Errorf("%s: requests %v, want the chosen page %s fetched through the guarded fetcher", c.name, requests, c.requested)
		}
		for _, never := range c.never {
			if slices.Contains(requests, never) {
				t.Errorf("%s: %s was requested", c.name, never)
			}
		}
	}
}
