package locate_test

import (
	"context"
	"path/filepath"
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
func (boards) Role(string) string                                         { return "" }
func (boards) HostJob(context.Context, string) (string, error)            { return "", fetch.ErrNotFound }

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
		{"a private address on the way, refused by the fetcher", own, fetchtest.MapEntry{Err: fetch.ErrRefused}, ""},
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
	if _, err := database.Exec(`INSERT INTO vacancy (id, identity, title, company, url, apply_url, first_seen, last_seen) VALUES (1, 'a', 'Platform Engineer', 'Fernhill Labs', 'https://boards.greenhouse.io/fernhill/jobs/4001', '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, page, embedded string
		want                 int
	}{
		{"a company page that embeds the posting", "https://careers.fernhill.example/open-roles", "https://boards.greenhouse.io/fernhill/jobs/4001", 1},
		{"the same posting on another Greenhouse host", "https://job-boards.greenhouse.io/fernhill/jobs/4001", "", 1},
		{"another job of the same board", "https://job-boards.greenhouse.io/fernhill/jobs/4002", "", 0},
		{"the same job number on another board", "https://job-boards.greenhouse.io/northwind/jobs/4001", "", 0},
	} {
		found, err := locate.FindVacancy(context.Background(), database, listing.Canonical, source.Posting, c.page, c.embedded)
		if err != nil || len(found) != c.want {
			t.Errorf("%s: found %+v (%v), want %d", c.name, found, err, c.want)
		}
	}
}
