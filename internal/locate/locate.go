package locate

import (
	"cmp"
	"context"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/text"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

const (
	WayListing = "listing"
	WayBoard   = "board"
)

type Vacancy struct {
	ID               int64
	Title            string
	Company          string
	URL              string
	ApplyURL         string
	Searched, Manual bool
}

func (v Vacancy) class() string {
	if v.Manual {
		return "user"
	}
	return "background"
}

type Link struct {
	URL          string
	System       string
	Way          string
	Email, Quota string
}

type Job struct {
	Title   string
	Company string
	URL     string
}

type Boards interface {
	Jobs(ctx context.Context, system, board string) ([]Job, error)
	Posting(raw string) (system, address string, ok bool)
	Canonical(raw string) (string, error)
	Norm(s string) string
	Role(host string) string
	HostJob(ctx context.Context, raw string) (board string, err error)
	ApplyLink(body []byte, base string) string
}

type Locator interface {
	Locate(ctx context.Context, v Vacancy, deep bool) (Link, error)
}

type Finder struct {
	Fetcher fetch.Fetcher
	Boards  Boards
	Search  websearch.WebSearch
	Model   func(kind, class string, vacancy ...int64) models.Model
	Count   func(ctx context.Context, class string, vacancy int64) error
}

var boardSystems = []string{"greenhouse", "lever", "ashby"}

var (
	boardName   = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
	embedToken  = regexp.MustCompile(`greenhouse\.io/embed/[^"'\s<>]*?[?&;]for=([A-Za-z0-9_-]+)`)
	boardToken  = regexp.MustCompile(`"boardToken"\s*:\s*"([A-Za-z0-9_-]+)"`)
	jobIDDigits = regexp.MustCompile(`^[0-9]+$`)
	titleTag    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

func (f Finder) Locate(ctx context.Context, v Vacancy, deep bool) (Link, error) {
	var first error
	for _, step := range []func(context.Context, Vacancy) (Link, error){f.fromListing, f.fromBoards} {
		link, err := step(ctx, v)
		if link.URL != "" {
			return link, nil
		}
		if first == nil {
			first = err
		}
	}
	if deep {
		link, err := f.fromWeb(ctx, v)
		if link != (Link{}) {
			return link, err
		}
		first = cmp.Or(err, first)
	}
	return Link{}, first
}

func absent(err error) bool {
	return errors.Is(err, fetch.ErrNotFound) || errors.Is(err, fetch.ErrBlocked) || errors.Is(err, fetch.ErrRefused)
}

type siteRule func(final string, body []byte) (Link, bool)

type follow struct {
	site siteRule
	lead func(fetch.Response) Link
}

func (f Finder) fromListing(ctx context.Context, v Vacancy) (Link, error) {
	var first error
	if v.ApplyURL != "" {
		link, _, err := f.follow(ctx, v, v.ApplyURL, follow{site: f.applyRule(v)})
		if link.URL != "" {
			return link, nil
		}
		first = err
	}
	link, _, err := f.follow(ctx, v, v.URL, follow{site: f.ownRule(v), lead: func(resp fetch.Response) Link {
		if v.ApplyURL != "" {
			return Link{}
		}
		apply := f.Boards.ApplyLink(resp.Body, cmp.Or(resp.URL, v.URL))
		if apply == "" {
			return Link{}
		}
		link, _, _ := f.follow(ctx, v, apply, follow{site: f.applyRule(v)})
		return link
	}})
	return link, cmp.Or(err, first)
}

func (f Finder) ownRule(v Vacancy) siteRule {
	return func(final string, body []byte) (Link, bool) {
		clean, err := f.Boards.Canonical(final)
		if err != nil {
			return Link{}, false
		}
		if _, ok := f.accept(v, websearch.Result{URL: clean, Title: pageTitle(body)}); !ok {
			return Link{}, false
		}
		return Link{URL: clean, System: "site", Way: WayListing}, true
	}
}

func (f Finder) applyRule(v Vacancy) siteRule {
	return func(final string, body []byte) (Link, bool) {
		u, err := url.Parse(final)
		if err != nil || f.Boards.Role(u.Hostname()) != "" || !f.titled(v, pageTitle(body)) {
			return Link{}, false
		}
		canon, err := f.Boards.Canonical(final)
		return Link{URL: cmp.Or(canon, final), System: "site", Way: WayListing}, true
	}
}

func (f Finder) follow(ctx context.Context, v Vacancy, raw string, o follow) (Link, fetch.Response, error) {
	if system, address, ok := f.Boards.Posting(raw); ok {
		return Link{URL: address, System: system, Way: WayListing}, fetch.Response{}, nil
	}
	resp, err := f.Fetcher.Get(ctx, raw, fetch.Opt{})
	if err != nil {
		if !absent(err) {
			return Link{}, fetch.Response{}, err
		}
		link, err := f.hostBoard(ctx, raw)
		return link, fetch.Response{}, err
	}
	if o.lead != nil {
		if link := o.lead(resp); link.URL != "" {
			return link, resp, nil
		}
	}
	final := cmp.Or(resp.URL, raw)
	if system, address, ok := f.Boards.Posting(final); ok {
		return Link{URL: address, System: system, Way: WayListing}, resp, nil
	}
	u, err := url.Parse(final)
	if err != nil {
		return Link{}, resp, nil
	}
	if id := u.Query().Get("gh_jid"); jobIDDigits.MatchString(id) {
		for _, re := range []*regexp.Regexp{embedToken, boardToken} {
			if m := re.FindSubmatch(resp.Body); m != nil {
				return greenhouseLink(string(m[1]), id), resp, nil
			}
		}
		if link, err := f.hostBoard(ctx, final); link.URL != "" || err != nil {
			return link, resp, err
		}
	}
	if o.site != nil {
		if link, ok := o.site(final, resp.Body); ok {
			return link, resp, nil
		}
	}
	return Link{}, resp, nil
}

func pageTitle(body []byte) string {
	m := titleTag.FindSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.Join(strings.Fields(html.UnescapeString(string(m[1]))), " ")
}

func greenhouseLink(token, id string) Link {
	return Link{URL: "https://boards.greenhouse.io/" + token + "/jobs/" + id, System: "greenhouse", Way: WayListing}
}

func (f Finder) hostBoard(ctx context.Context, raw string) (Link, error) {
	board, err := f.Boards.HostJob(ctx, raw)
	if err != nil {
		if absent(err) {
			err = nil
		}
		return Link{}, err
	}
	u, _ := url.Parse(raw)
	return greenhouseLink(board, u.Query().Get("gh_jid")), nil
}

func companyKey(name string) string {
	return strings.Join(text.CompanyWords(name), "")
}

var titleSeparators = []string{" - ", " – ", " | ", " (", ", ", " @ ", " at "}

const applicationPrefix = "Job Application for "

func (f Finder) head(title string) string {
	if len(title) > len(applicationPrefix) && strings.EqualFold(title[:len(applicationPrefix)], applicationPrefix) {
		title = title[len(applicationPrefix):]
	}
	cut := len(title)
	for _, sep := range titleSeparators {
		if i := strings.Index(title, sep); i >= 0 && i < cut {
			cut = i
		}
	}
	return f.Boards.Norm(title[:cut])
}

func (f Finder) fromBoards(ctx context.Context, v Vacancy) (Link, error) {
	words := text.CompanyWords(v.Company)
	company, title := companyKey(v.Company), f.Boards.Norm(v.Title)
	if company == "" || title == "" {
		return Link{}, nil
	}
	var first error
	for brand, e := range employers {
		if companyKey(brand) != company {
			continue
		}
		jobs, err := f.Boards.Jobs(ctx, e.System, e.Board)
		if err != nil && !absent(err) {
			first = err
		}
		for _, j := range jobs {
			jt := f.Boards.Norm(j.Title)
			if jt == title && strings.Contains(" "+jt+" ", " "+f.Boards.Norm(brand)+" ") {
				return Link{URL: j.URL, System: e.System, Way: WayBoard}, nil
			}
		}
	}
	tried := map[string]bool{}
	for _, name := range []string{strings.Join(words, "-"), company} {
		if tried[name] || !boardName.MatchString(name) {
			continue
		}
		tried[name] = true
		for _, system := range boardSystems {
			jobs, err := f.Boards.Jobs(ctx, system, name)
			if err != nil {
				if !absent(err) && first == nil {
					first = err
				}
				continue
			}
			var loose []Job
			for _, j := range jobs {
				if companyKey(j.Company) != company {
					continue
				}
				switch jt := f.Boards.Norm(j.Title); {
				case jt == title:
					return Link{URL: j.URL, System: system, Way: WayBoard}, nil
				case f.head(j.Title) == title || f.head(v.Title) == jt:
					loose = append(loose, j)
				}
			}
			if len(loose) == 1 {
				return Link{URL: loose[0].URL, System: system, Way: WayBoard}, nil
			}
			return Link{}, nil
		}
	}
	return Link{}, first
}

func Subject(vacancy int64) string { return strconv.FormatInt(vacancy, 10) }
