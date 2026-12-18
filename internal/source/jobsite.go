package source

import (
	"bytes"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode"

	"github.com/sifty-works/sifty-server/internal/fetch"
	xhtml "golang.org/x/net/html"
)

var jobWords = []string{"job", "jobs", "vacancy", "vacancies", "career", "careers"}

func namesJobs(text string) bool {
	words := strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) })
	return slices.ContainsFunc(words, func(w string) bool { return slices.Contains(jobWords, w) })
}

func JobSite(ctx context.Context, f fetch.Fetcher, address string) (looks, read bool) {
	u, err := url.Parse(address)
	if err != nil {
		return false, false
	}
	mod, site := For(u)
	postings, err := List(ctx, f, mod, site)
	switch {
	case err == nil && len(postings) > 0:
		return true, true
	case err != nil && !errors.Is(err, ErrNothingRecognised):
		return namesJobs(address), false
	}
	resp, err := f.Get(ctx, address, fetch.Opt{})
	if err != nil {
		return namesJobs(address), false
	}
	return namesJobs(address) || namesJobs(pageHeads(resp.Body)), true
}

func pageHeads(body []byte) string {
	doc, err := xhtml.Parse(bytes.NewReader(body))
	if err != nil {
		return ""
	}
	var sb strings.Builder
	htmlWalk(doc, func(n *xhtml.Node) bool {
		if n.Type != xhtml.ElementNode || !isHead(n.Data) {
			return true
		}
		htmlWalk(n, func(t *xhtml.Node) bool {
			if t.Type == xhtml.TextNode {
				sb.WriteString(t.Data + " ")
			}
			return true
		})
		return false
	})
	return sb.String()
}

func isHead(tag string) bool {
	return tag == "title" || len(tag) == 2 && tag[0] == 'h' && tag[1] >= '1' && tag[1] <= '6'
}
