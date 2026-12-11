package locate

import (
	"cmp"
	"context"
	"errors"
	"html"
	"log/slog"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/text"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

const quickTimeout = 5 * time.Second

const (
	WayListing = "listing"
	WayBoard   = "board"
	WayText    = "text"
)

type Vacancy struct {
	ID               int64
	Account          int64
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
	Links(body []byte, base string) (apply string, links []string, text string)
}

type Hit struct {
	Vacancy
	Address string
}

type Catalogue interface {
	Vacancy(ctx context.Context, id int64) (Vacancy, bool, error)
	AtAddress(ctx context.Context, host, path string) ([]Hit, error)
	VacancyExists() string
}

type Locator interface {
	Locate(ctx context.Context, v Vacancy, deep bool) (Link, error)
}

type Finder struct {
	Fetcher fetch.Fetcher
	Boards  Boards
	Search  func(ctx context.Context, class string, account int64, vacancy int64) (ws websearch.WebSearch, browser bool, err error)
	Model   func(kind, class string, vacancy ...int64) models.Model
	Check   func(ctx context.Context, class string, account int64) error
	Record  func(ctx context.Context, class, provider string, account, vacancy int64)
	Log     *slog.Logger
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
	var email string
	for _, step := range []func(context.Context, Vacancy) (Link, error){f.fromListing, f.fromBoards} {
		link, err := step(ctx, v)
		if link.URL != "" {
			return link, nil
		}
		email = cmp.Or(email, link.Email)
		if first == nil {
			first = err
		}
	}
	link, own := f.fromWikidata(ctx, v)
	if link.URL != "" {
		return link, nil
	}
	email = cmp.Or(email, link.Email)
	if deep {
		link, err := f.fromWeb(ctx, v, own)
		if link != (Link{}) {
			if link.URL == "" {
				link.Email = cmp.Or(link.Email, email)
			}
			return link, err
		}
		first = cmp.Or(err, first)
	}
	return Link{Email: email}, first
}

func absent(err error) bool {
	return errors.Is(err, fetch.ErrNotFound) || errors.Is(err, fetch.ErrBlocked) || errors.Is(err, fetch.ErrRefused)
}

func (f Finder) fromListing(ctx context.Context, v Vacancy) (Link, error) {
	var applyErr error
	if v.ApplyURL != "" {
		var link Link
		if link, applyErr = f.follow(ctx, v, v.ApplyURL, true, nil); link.URL != "" {
			return link, nil
		}
	}
	var links []string
	var text string
	link, err := f.follow(ctx, v, v.URL, false, func(resp fetch.Response) Link {
		var apply string
		apply, links, text = f.Boards.Links(resp.Body, cmp.Or(resp.URL, v.URL))
		if _, _, ok := f.Boards.Posting(apply); ok {
			links = append([]string{apply}, links...)
		} else if v.ApplyURL == "" && apply != "" {
			link, err := f.follow(ctx, v, apply, true, nil)
			applyErr = err
			return link
		}
		return Link{}
	})
	if link.URL == "" && err == nil {
		link = f.fromText(ctx, v, links, text)
	}
	return link, cmp.Or(err, applyErr)
}

func (f Finder) follow(ctx context.Context, v Vacancy, raw string, apply bool, lead func(fetch.Response) Link) (Link, error) {
	if system, address, ok := f.Boards.Posting(raw); ok {
		return Link{URL: address, System: system, Way: WayListing}, nil
	}
	resp, err := f.get(ctx, raw, apply)
	if err != nil {
		if !absent(err) {
			return Link{}, err
		}
		return f.hostBoard(ctx, raw)
	}
	if lead != nil {
		if link := lead(resp); link.URL != "" {
			return link, nil
		}
	}
	final := cmp.Or(resp.URL, raw)
	if system, address, ok := f.Boards.Posting(final); ok {
		return Link{URL: address, System: system, Way: WayListing}, nil
	}
	u, err := url.Parse(final)
	if err != nil {
		return Link{}, nil
	}
	if id := u.Query().Get("gh_jid"); jobIDDigits.MatchString(id) {
		for _, re := range []*regexp.Regexp{embedToken, boardToken} {
			if m := re.FindSubmatch(resp.Body); m != nil {
				return greenhouseLink(string(m[1]), id), nil
			}
		}
		if link, err := f.hostBoard(ctx, final); link.URL != "" || err != nil {
			return link, err
		}
	}
	if link, ok := f.page(v, final, resp.Body, apply); ok {
		link.Way = WayListing
		return link, nil
	}
	return Link{}, nil
}

func (f Finder) get(ctx context.Context, raw string, quick bool) (fetch.Response, error) {
	opt := fetch.Opt{}
	if quick {
		opt.Timeout = quickTimeout
	}
	return f.Fetcher.Get(ctx, raw, opt)
}

func (f Finder) page(v Vacancy, final string, body []byte, apply bool) (Link, bool) {
	u, err := url.Parse(final)
	clean, cerr := f.Boards.Canonical(final)
	if err != nil || cerr != nil {
		return Link{}, false
	}
	title := pageTitle(body)
	if apply {
		return Link{URL: clean, System: "site"}, f.Boards.Role(u.Hostname()) != "aggregator" && f.titled(v, title)
	}
	return f.accept(v, websearch.Result{URL: clean, Title: title})
}

func pageTitle(body []byte) string {
	m := titleTag.FindSubmatch(body)
	if m == nil {
		return ""
	}
	return strings.Join(strings.Fields(html.UnescapeString(string(m[1]))), " ")
}

func (f Finder) fromText(ctx context.Context, v Vacancy, links []string, text string) Link {
	listing, _ := url.Parse(v.URL)
	tried := 0
	for _, raw := range links {
		ref, err := url.Parse(raw)
		if err != nil || !f.foreign(listing, ref) {
			continue
		}
		if tried++; tried > 5 {
			break
		}
		resp, err := f.get(ctx, raw, true)
		if err != nil {
			continue
		}
		if link, ok := f.page(v, cmp.Or(resp.URL, raw), resp.Body, false); ok {
			link.Way = WayText
			return link
		}
	}
	return Link{Email: f.email(v, []byte(text), false)}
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
