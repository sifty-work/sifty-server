package locate_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/source"
)

type boards struct{}

func (boards) Jobs(context.Context, string, string) ([]locate.Job, error) { return nil, nil }
func (boards) Posting(raw string) (string, string, bool)                  { return source.Posting(raw) }
func (boards) Norm(s string) string                                       { return strings.TrimSpace(listing.FTSNorm(s)) }
func (boards) Canonical(raw string) (string, error)                       { return listing.Canonical(raw) }
func (boards) Role(host string) string                                    { return source.Role(host) }
func (boards) HostJob(context.Context, string) (string, error)            { return "", fetch.ErrNotFound }
func (boards) ApplyLink(body []byte, base string) string                  { return source.ApplyLink(body, base) }

func page(final, title, body string) fetchtest.MapEntry {
	return fetchtest.MapEntry{Response: fetch.Response{URL: final, Status: 200, Body: []byte("<html><head><title>" + title + "</title></head><body>" + body + "</body></html>")}}
}

func finder(t *testing.T, web *fetchtest.Map) locate.Finder {
	return locate.Finder{Fetcher: web, Boards: boards{}, Count: func(context.Context, string, int64) error {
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
		if c.wantTried != nil && !slices.Equal(web.Requests(), c.wantTried) {
			t.Errorf("%s: requests %v, want %v", c.name, web.Requests(), c.wantTried)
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
		finder := locate.Finder{Fetcher: web, Boards: boards{}, Count: func(context.Context, string, int64) error {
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
		found, err := locate.FindVacancy(context.Background(), database, listing.Canonical, source.Posting, c.page, "")
		var ids []int64
		for _, v := range found {
			ids = append(ids, v.ID)
		}
		if err != nil || !slices.Equal(ids, c.want) {
			t.Errorf("%s: found %v (%v), want %v", c.name, ids, err, c.want)
		}
	}
}
