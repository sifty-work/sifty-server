package locate

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/text"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

const WayWeb = "web"

var (
	anchor  = regexp.MustCompile(`(?is)<a\s[^>]*?href\s*=\s*["']([^"']+)["'][^>]*>(.*?)</a>`)
	tag     = regexp.MustCompile(`(?s)<[^>]*>`)
	address = regexp.MustCompile(`(?i)(mailto:)?([a-z0-9._+-]+)@([a-z0-9-]+(?:\.[a-z0-9-]+)+)`)
)

func (f Finder) fromWeb(ctx context.Context, v Vacancy, site bool) (Link, error) {
	link, err := f.byTitle(ctx, v)
	if link.URL == "" && err == nil && !site {
		link, err = f.byCareers(ctx, v)
	}
	var quota websearch.QuotaError
	var capped models.CapError
	switch {
	case errors.As(err, &quota), errors.As(err, &capped):
		return Link{Quota: err.Error()}, nil
	case errors.Is(err, websearch.ErrNotConfigured):
		return Link{}, nil
	}
	return link, cmp.Or(err, ctx.Err())
}

func (f Finder) own(host, company string) bool {
	labels := strings.Split(strings.ToLower(host), ".")
	if n := len(labels); n >= 3 && slices.Contains([]string{"co", "com", "org", "net", "gov", "edu", "ac"}, labels[n-2]) {
		labels = labels[:n-1]
	}
	key := companyKey(company)
	return len(labels) >= 2 && key != "" && strings.ReplaceAll(labels[len(labels)-2], "-", "") == key
}

func (f Finder) titled(v Vacancy, title string) bool {
	return f.head(title) == f.Boards.Norm(v.Title) || f.Boards.Norm(title) == f.Boards.Norm(v.Title)
}

func (f Finder) names(v Vacancy, s string) bool {
	words := strings.Join(text.CompanyWords(v.Company), " ")
	return words != "" && strings.Contains(" "+f.Boards.Norm(s)+" ", " "+words+" ")
}

func (f Finder) accept(v Vacancy, r websearch.Result) (Link, bool) {
	titled := f.titled(v, r.Title)
	if system, canon, ok := f.Boards.Posting(r.URL); ok {
		return Link{URL: canon, System: system, Way: WayWeb}, titled && f.names(v, canon+" "+r.Title)
	}
	u, err := url.Parse(r.URL)
	return Link{URL: r.URL, System: "site", Way: WayWeb}, err == nil && titled && f.own(u.Hostname(), v.Company)
}

const browserResults = 10

func (f Finder) search(ctx context.Context, v Vacancy, q string) ([]websearch.Result, bool, error) {
	ws, browser, err := f.Search(ctx, v.class(), v.Account, v.ID)
	if err != nil {
		return nil, false, err
	}
	if browser {
		results, _, err := ws.Search(ctx, q)
		return f.vetted(results), true, err
	}
	if err := f.Check(ctx, v.class(), v.Account); err != nil {
		return nil, false, err
	}
	results, provider, err := ws.Search(ctx, q)
	if provider != "" {
		f.Record(ctx, v.class(), provider, v.Account, v.ID)
	}
	return results, false, err
}

func (f Finder) vetted(results []websearch.Result) []websearch.Result {
	kept := slices.Clone(results[:min(len(results), browserResults)])
	return slices.DeleteFunc(kept, func(r websearch.Result) bool {
		u, err := url.Parse(r.URL)
		if err != nil || u.Scheme != "http" && u.Scheme != "https" {
			return true
		}
		ip := net.ParseIP(u.Hostname())
		return ip != nil && !fetch.PublicOnly(ip)
	})
}

func (f Finder) fetched(ctx context.Context, v Vacancy, chosen Link) Link {
	resp, err := f.get(ctx, chosen.URL, true)
	if err != nil {
		return Link{}
	}
	link, ok := f.page(v, cmp.Or(resp.URL, chosen.URL), resp.Body, false)
	if !ok {
		return Link{}
	}
	return link
}

func (f Finder) byTitle(ctx context.Context, v Vacancy) (Link, error) {
	results, browser, err := f.search(ctx, v, `"`+v.Title+`" `+v.Company)
	if err != nil {
		return Link{}, err
	}
	passed := slices.DeleteFunc(results, func(r websearch.Result) bool { _, ok := f.accept(v, r); return !ok })
	if len(passed) > 1 {
		if passed, err = f.choose(ctx, v, passed); err != nil {
			return Link{}, err
		}
	}
	if len(passed) == 0 {
		return Link{}, nil
	}
	link, _ := f.accept(v, passed[0])
	if browser {
		link = f.fetched(ctx, v, link)
	}
	return link, nil
}

func (f Finder) choose(ctx context.Context, v Vacancy, passed []websearch.Result) ([]websearch.Result, error) {
	task := models.NamedTask("choose_employer_page")
	list, _ := json.Marshal(passed)
	var reply struct{ Choice int }
	parts := []models.Part{
		{Name: "JOB", Text: fmt.Sprintf("%q at %q", v.Title, v.Company)},
		{Name: "PAGES", Text: string(list)},
	}
	if _, err := task.Ask(ctx, f.Model(task.Work, v.class(), v.ID), parts, models.Asks, &reply); err != nil {
		return nil, err
	}
	if reply.Choice < 1 || reply.Choice > len(passed) {
		return nil, nil
	}
	return passed[reply.Choice-1 : reply.Choice], nil
}

func (f Finder) byCareers(ctx context.Context, v Vacancy) (Link, error) {
	results, _, err := f.search(ctx, v, v.Company)
	if err != nil {
		return Link{}, err
	}
	own := slices.DeleteFunc(results, func(r websearch.Result) bool {
		u, err := url.Parse(r.URL)
		return err != nil || !f.own(u.Hostname(), v.Company)
	})
	if len(own) == 0 {
		return Link{}, nil
	}
	home, _ := url.Parse(own[0].URL)
	return f.site(ctx, v, home.Scheme+"://"+home.Host+"/", own, false), nil
}

func (f Finder) site(ctx context.Context, v Vacancy, home string, hints []websearch.Result, quick bool) Link {
	pages := []string{home}
	var email string
	for i := 0; i < len(pages); i++ {
		var body []byte
		var base *url.URL
		if resp, err := f.get(ctx, pages[i], quick); err == nil {
			base, _ = url.Parse(cmp.Or(resp.URL, pages[i]))
			body = resp.Body
			found := f.scan(v, base, body)
			if found.URL != "" {
				return found
			}
			email = cmp.Or(email, found.Email)
		}
		if next := careersPage(hints, pages[0], base, body); i == 0 && next != "" {
			pages = append(pages, next)
		}
	}
	return Link{Email: email}
}

func careersPath(p string) bool { return strings.Contains(p, "career") || strings.Contains(p, "job") }

func careersPage(own []websearch.Result, home string, base *url.URL, body []byte) string {
	var next string
	for _, r := range own {
		if u, err := url.Parse(r.URL); err == nil && r.URL != home {
			if careersPath(u.Path) {
				return r.URL
			}
			next = cmp.Or(next, r.URL)
		}
	}
	if base != nil {
		for _, m := range anchor.FindAllSubmatch(body, -1) {
			if ref, err := base.Parse(html.UnescapeString(string(m[1]))); err == nil && ref.Host == base.Host && careersPath(ref.Path) {
				return ref.String()
			}
		}
	}
	return next
}

func (f Finder) scan(v Vacancy, base *url.URL, body []byte) Link {
	title := f.Boards.Norm(v.Title)
	listing, _ := url.Parse(v.URL)
	var other Link
	for _, m := range anchor.FindAllSubmatch(body, -1) {
		ref, err := base.Parse(html.UnescapeString(string(m[1])))
		if err != nil || f.head(html.UnescapeString(tag.ReplaceAllString(string(m[2]), " "))) != title {
			continue
		}
		if system, canon, ok := f.Boards.Posting(ref.String()); ok {
			return Link{URL: canon, System: system, Way: WayWeb}
		}
		if other.URL == "" && f.foreign(listing, ref) {
			other = Link{URL: ref.String(), System: "site", Way: WayWeb}
		}
	}
	if other.URL != "" {
		return other
	}
	return Link{Email: f.email(v, body, careersPath(base.Path))}
}

func (f Finder) foreign(listing, ref *url.URL) bool {
	return (ref.Scheme == "http" || ref.Scheme == "https") && (listing == nil || !strings.EqualFold(ref.Hostname(), listing.Hostname())) && f.Boards.Role(ref.Hostname()) != "aggregator"
}

func (f Finder) email(v Vacancy, body []byte, careers bool) string {
	for _, m := range address.FindAllSubmatch(body, -1) {
		local, domain := strings.ToLower(string(m[2])), strings.ToLower(string(m[3]))
		if f.own(domain, v.Company) && (slices.Contains([]string{"careers", "jobs", "hiring", "talent"}, local) || len(m[1]) > 0 && careers) {
			return local + "@" + domain
		}
	}
	return ""
}
