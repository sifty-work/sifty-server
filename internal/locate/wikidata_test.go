package locate_test

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

const (
	wikidataAPI   = "https://www.wikidata.org/w/api.php?"
	wikidataAgent = "Sifty/1.0 (https://github.com/sifty-work/sifty-server)"
	listingPage   = "https://jobs.boardsample.example/view/1"
)

type item struct{ id, label, site string }

func jsonAnswer(body string) fetchtest.MapEntry {
	return fetchtest.MapEntry{Response: fetch.Response{Status: 200, ContentType: "application/json", Body: []byte(body)}}
}

func wikidataSearchURL(company string) string {
	return wikidataAPI + url.Values{"action": {"wbsearchentities"}, "search": {company}, "type": {"item"}, "limit": {"5"}, "language": {"en"}, "maxlag": {"5"}, "format": {"json"}}.Encode()
}

func wikidata(web *fetchtest.Map, company string, items ...item) {
	var found, claims, ids []string
	for _, it := range items {
		found = append(found, fmt.Sprintf(`{"id":%q,"match":{"text":%q}}`, it.id, it.label))
		statement := ""
		if it.site != "" {
			statement = fmt.Sprintf(`{"mainsnak":{"datavalue":{"value":%q}}}`, it.site)
		}
		claims = append(claims, fmt.Sprintf(`%q:{"claims":{"P856":[%s]}}`, it.id, statement))
		if it.label == company {
			ids = append(ids, it.id)
		}
	}
	web.Set(wikidataSearchURL(company), jsonAnswer(`{"search":[`+strings.Join(found, ",")+`]}`))
	web.Set(wikidataAPI+url.Values{"action": {"wbgetentities"}, "ids": {strings.Join(ids, "|")}, "props": {"claims"}, "maxlag": {"5"}, "format": {"json"}}.Encode(),
		jsonAnswer(`{"entities":{`+strings.Join(claims, ",")+`}}`))
}

func wikidataRequests(web *fetchtest.Map) (out []string) {
	for _, r := range web.Requests() {
		if strings.HasPrefix(r, wikidataAPI) {
			out = append(out, r)
		}
	}
	return out
}

func logged(t *testing.T, f locate.Finder) (locate.Finder, func() string) {
	var buf bytes.Buffer
	f.Log = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
		if a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}))
	return f, func() string { return buf.String() }
}

type searchStub struct{ queries []string }

func (s *searchStub) Search(_ context.Context, q string) ([]websearch.Result, error) {
	s.queries = append(s.queries, q)
	return nil, nil
}

func withSearch(web *fetchtest.Map, stub *searchStub, modelCalls *models.FakeModel) locate.Finder {
	return locate.Finder{Fetcher: web, Boards: boards{}, Search: stub,
		Model: func(string, string, ...int64) models.Model { return modelCalls },
		Count: func(context.Context, string, int64) error { return nil }}
}

func TestWikidataFindsJobThroughOwnSite(t *testing.T) {
	const (
		greenhouse = "https://boards.greenhouse.io/quillbrook/jobs/123"
		elsewhere  = "https://jobs.quillbrook-careers.net/roles/5"
		home       = "https://quillbrook.com/"
		careers    = "https://quillbrook.com/careers"
	)
	for _, c := range []struct {
		name, careers string
		want          locate.Link
		reason        string
	}{
		{"a careers page that links the job on Greenhouse", `<a href="` + greenhouse + `">Data Engineer</a>`, locate.Link{URL: greenhouse, System: "greenhouse", Way: locate.WayWikidata}, "found"},
		{"a careers page that links the job on a host with no site description", `<a href="` + elsewhere + `">Data Engineer</a>`, locate.Link{URL: elsewhere, System: "site", Way: locate.WayWikidata}, "found"},
		{"a careers page that shows only an address", `<p>Write to careers@quillbrook.com</p>`, locate.Link{Email: "careers@quillbrook.com"}, "email"},
	} {
		web := fetchtest.NewMap()
		wikidata(web, "Quillbrook", item{"Q1", "Quillbrook", "https://quillbrook.com"})
		web.Set(home, page(home, "Quillbrook", `<a href="/careers">Careers</a>`))
		web.Set(careers, page(careers, "Careers", c.careers))
		f, log := logged(t, finder(t, web))
		link, err := f.Locate(context.Background(), locate.Vacancy{ID: 7, Title: "Data Engineer", Company: "Quillbrook", URL: listingPage}, false)
		if err != nil || link != c.want {
			t.Errorf("%s: link %+v (%v), want %+v", c.name, link, err, c.want)
		}
		if !strings.Contains(log(), "reason="+c.reason) {
			t.Errorf("%s: log %q, want reason %s", c.name, log(), c.reason)
		}
	}
}

func TestWikidataRefusesOtherHostOrTwoSites(t *testing.T) {
	for _, c := range []struct {
		name, company string
		items         []item
		reason        string
		notRequested  string
	}{
		{"a website whose host is not the company's name", "Acme", []item{{"Q2", "Acme", "https://acmecorp.io"}}, "not own host", "acmecorp.io"},
		{"two items with two websites", "Borealis", []item{{"Q3", "Borealis", "https://borealis.com"}, {"Q4", "Borealis", "https://borealis.de"}}, "several websites", "borealis."},
		{"an item named differently", "Cobalt", []item{{"Q5", "Cobalt Systems", "https://cobalt.com"}}, "no item", "cobalt.com"},
	} {
		web := fetchtest.NewMap()
		wikidata(web, c.company, c.items...)
		f, log := logged(t, finder(t, web))
		link, err := f.Locate(context.Background(), locate.Vacancy{ID: 8, Title: "Data Engineer", Company: c.company, URL: listingPage}, false)
		if err != nil || link != (locate.Link{}) {
			t.Errorf("%s: link %+v (%v), want nothing", c.name, link, err)
		}
		if !strings.Contains(log(), "reason=\""+c.reason+"\"") {
			t.Errorf("%s: log %q, want reason %s", c.name, log(), c.reason)
		}
		for _, r := range web.Requests() {
			if strings.Contains(r, c.notRequested) || c.reason == "no item" && strings.Contains(r, "wbgetentities") {
				t.Errorf("%s: %s was requested", c.name, r)
			}
		}
	}
}

func TestWikidataRequestsCarryOnlyNameAndNoPaidCalls(t *testing.T) {
	v := locate.Vacancy{ID: 9, Title: "Data Engineer", Company: "Quillbrook", URL: listingPage}
	build := func() *fetchtest.Map {
		web := fetchtest.NewMap()
		wikidata(web, "Quillbrook", item{"Q1", "Quillbrook", "https://quillbrook.com"})
		web.Set("https://quillbrook.com/", page("https://quillbrook.com/", "Quillbrook", "No openings"))
		return web
	}

	web, stub, model := build(), &searchStub{}, &models.FakeModel{}
	if link, err := withSearch(web, stub, model).Locate(context.Background(), v, false); err != nil || link != (locate.Link{}) {
		t.Fatalf("link %+v (%v)", link, err)
	}
	if len(stub.queries) != 0 || len(model.Calls()) != 0 {
		t.Errorf("web searches %q and %d model calls without a provider pass, want none", stub.queries, len(model.Calls()))
	}
	keys := map[string][]string{
		"wbsearchentities": {"action", "format", "language", "limit", "maxlag", "search", "type"},
		"wbgetentities":    {"action", "format", "ids", "maxlag", "props"},
	}
	asked := wikidataRequests(web)
	if len(asked) != 2 {
		t.Fatalf("Wikidata requests %q, want the search and the claims", asked)
	}
	for i, r := range web.Requests() {
		if !strings.HasPrefix(r, wikidataAPI) {
			continue
		}
		u, err := url.Parse(r)
		if err != nil || u.Host != "www.wikidata.org" || u.Path != "/w/api.php" {
			t.Fatalf("request %q is not the Wikidata API", r)
		}
		q := u.Query()
		var got []string
		for k := range q {
			got = append(got, k)
		}
		slices.Sort(got)
		if want := keys[q.Get("action")]; !slices.Equal(got, want) {
			t.Errorf("%s request carries keys %v, want %v", q.Get("action"), got, want)
		}
		if name := q.Get("search"); q.Get("action") == "wbsearchentities" && name != "Quillbrook" || q.Get("action") == "wbgetentities" && q.Get("ids") != "Q1" {
			t.Errorf("request %q carries more than the company's name or an id it was given", r)
		}
		if opt := web.Opts()[i]; opt.Agent != wikidataAgent || opt.Accept != "application/json" {
			t.Errorf("request %q options %+v, want the Sifty User-Agent and JSON", r, opt)
		}
	}

	web, stub, model = build(), &searchStub{}, &models.FakeModel{}
	if _, err := withSearch(web, stub, model).Locate(context.Background(), v, true); err != nil {
		t.Fatal(err)
	}
	if want := []string{`"Data Engineer" Quillbrook`}; !slices.Equal(stub.queries, want) {
		t.Errorf("web searches %q after step 2b found the site, want only %q", stub.queries, want)
	}
}

func TestWikidataFailureGoesOn(t *testing.T) {
	for _, c := range []struct {
		name  string
		entry fetchtest.MapEntry
	}{
		{"no answer", fetchtest.MapEntry{Err: fetch.ErrTimeout}},
		{"an error status", fetchtest.MapEntry{Response: fetch.Response{Status: 500}}},
		{"a request to wait", fetchtest.MapEntry{Response: fetch.Response{Status: 503}, Header: http.Header{"Retry-After": {"5"}}}},
		{"maxlag in the answer", jsonAnswer(`{"error":{"code":"maxlag","info":"Waiting for a database server"}}`)},
		{"an HTML page", fetchtest.MapEntry{Response: fetch.Response{Status: 200, Body: []byte("<html><body>maintenance</body></html>")}}},
		{"an empty object", jsonAnswer(`{}`)},
	} {
		web := fetchtest.NewMap()
		web.Set(wikidataSearchURL("Quillbrook"), c.entry)
		stub := &searchStub{}
		f, log := logged(t, withSearch(web, stub, &models.FakeModel{}))
		link, err := f.Locate(context.Background(), locate.Vacancy{ID: 10, Title: "Data Engineer", Company: "Quillbrook", URL: listingPage}, true)
		if err != nil || link != (locate.Link{}) {
			t.Errorf("%s: link %+v (%v), want nothing and no error", c.name, link, err)
		}
		if want := []string{`"Data Engineer" Quillbrook`, "Quillbrook"}; !slices.Equal(stub.queries, want) {
			t.Errorf("%s: web searches %q, want %q", c.name, stub.queries, want)
		}
		if asked := wikidataRequests(web); len(asked) != 1 {
			t.Errorf("%s: Wikidata requests %q, want one and no retry", c.name, asked)
		}
		if !strings.Contains(log(), "reason=unavailable") {
			t.Errorf("%s: log %q, want reason unavailable", c.name, log())
		}
	}
}
