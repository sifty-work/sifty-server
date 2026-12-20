package fetch

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type Browser interface {
	Page(ctx context.Context, site, address string) (BrowserPage, error)
}

type BrowserPage struct {
	Status      int
	ContentType string
	URL         string
	Body        []byte
}

type browserFetcher struct {
	site    string
	browser Browser
	server  Fetcher
}

func NewBrowserFetcher(site string, browser Browser, server Fetcher) Fetcher {
	return browserFetcher{site: site, browser: browser, server: server}
}

func Origin(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + strings.ToLower(u.Host)
}

func (b browserFetcher) Get(ctx context.Context, address string, opt Opt) (Response, error) {
	if _, err := parseAndCheckURL(address); err != nil {
		return Response{}, err
	}
	if Origin(address) != b.site {
		return b.server.Get(ctx, address, opt)
	}
	page, err := b.browser.Page(ctx, b.site, address)
	if err != nil {
		return Response{}, err
	}
	if len(page.Body) > maxBodyBytes {
		return Response{}, wrapErr(ErrTransient, "response body exceeds 8 MB limit")
	}
	if err := StatusError(page.Status, nil, page.Body); err != nil {
		return Response{}, wrapErr(err, "HTTP %d from %s", page.Status, domainKey(hostOf(address)))
	}
	final := page.URL
	if final == "" {
		final = address
	}
	return Response{URL: final, Status: page.Status, ContentType: page.ContentType, Body: page.Body}, nil
}

func RetryAfter(value string, now time.Time) time.Duration {
	value = strings.TrimSpace(value)
	if seconds, err := strconv.Atoi(value); err == nil {
		return time.Duration(max(seconds, 0)) * time.Second
	}
	if at, err := http.ParseTime(value); err == nil {
		return max(at.Sub(now), 0)
	}
	return 0
}
