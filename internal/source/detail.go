package source

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/listing"
	xhtml "golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
	"net/url"
	"slices"
	"strings"
)

func extractBodyText(body []byte, attrs []Attr, fallback bool) string {
	doc, _ := xhtml.Parse(bytes.NewReader(body))
	inner := func(n *xhtml.Node) string {
		var b strings.Builder
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			_ = xhtml.Render(&b, c)
		}
		return b.String()
	}
	if len(attrs) > 0 {
		var blocks []string
		seen := map[*xhtml.Node]bool{}
		for _, a := range attrs {
			attr := strings.ToLower(a.Attr)
			htmlWalk(doc, func(n *xhtml.Node) bool {
				if n.Type != xhtml.ElementNode || seen[n] {
					return true
				}
				for _, na := range n.Attr {
					if strings.ToLower(na.Key) == attr && strings.Contains(na.Val, a.Substr) {
						seen[n] = true
						blocks = append(blocks, inner(n))
					}
				}
				return true
			})
		}
		if len(blocks) > 0 {
			return strings.Join(blocks, "\n")
		}
	}
	if !fallback {
		return ""
	}
	for _, tag := range []string{"main", "article", "body"} {
		var found *xhtml.Node
		htmlWalk(doc, func(n *xhtml.Node) bool {
			if found == nil && n.Type == xhtml.ElementNode && n.Data == tag {
				found = n
				return false
			}
			return found == nil
		})
		if found != nil {
			return inner(found)
		}
	}
	return ""
}

func companyFromPageTitle(body []byte) string {
	doc, _ := xhtml.Parse(bytes.NewReader(body))
	var text string
	htmlWalk(doc, func(n *xhtml.Node) bool {
		if text != "" {
			return false
		}
		if n.Type == xhtml.ElementNode && n.Data == "title" && n.FirstChild != nil {
			var sb strings.Builder
			htmlWalk(n, func(c *xhtml.Node) bool {
				if c.Type == xhtml.TextNode {
					sb.WriteString(c.Data)
				}
				return true
			})
			text = strings.Join(strings.Fields(sb.String()), " ")
			return false
		}
		return true
	})
	if text == "" {
		return ""
	}
	for _, sep := range []string{" | ", " - "} {
		if i := strings.Index(text, sep); i >= 0 {
			text = text[:i]
		}
	}
	text = strings.TrimSpace(text)
	if i := strings.LastIndex(text, " at "); i >= 0 {
		return strings.TrimSpace(text[i+4:])
	}
	return ""
}

func htmlWalk(n *xhtml.Node, fn func(*xhtml.Node) bool) {
	if n != nil && fn(n) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			htmlWalk(c, fn)
		}
	}
}

func firstText(n *xhtml.Node, pred func(*xhtml.Node) bool) string {
	var out string
	htmlWalk(n, func(c *xhtml.Node) bool {
		if out != "" {
			return false
		}
		if !pred(c) {
			return true
		}
		var sb strings.Builder
		htmlWalk(c, func(t *xhtml.Node) bool {
			if t.Type == xhtml.TextNode {
				sb.WriteString(t.Data)
			}
			return true
		})
		out = strings.Join(strings.Fields(sb.String()), " ")
		return false
	})
	return out
}

func Detail(ctx context.Context, f fetch.Fetcher, p listing.Posting, s Site) (listing.Posting, error) {
	if u, err := url.Parse(p.URL); err == nil {
		if mod, _ := For(u); mod != nil {
			if d, ok := mod.(Detailer); ok {
				return d.Detail(ctx, f, p)
			}
		}
		if gp, isGem, err := gemJobPost(ctx, f, u, p); isGem {
			return gp, err
		}
	}
	resp, err := f.Get(ctx, p.URL, fetch.Opt{})
	if err != nil {
		if errors.Is(err, fetch.ErrNotFound) || errors.Is(err, fetch.ErrBlocked) || errors.Is(err, fetch.ErrRefused) {
			if _, m, gerr := GreenhouseJob(ctx, f, p.URL); gerr == nil {
				return mergeDetail(p, m), nil
			}
		}
		return p, err
	}
	base := resp.URL
	if base == "" {
		base = p.URL
	}
	useBody := s.SkipJSONLD
	tryPageTitle := false
	gm, isGetro := getroCurrentJob(resp.Body)
	if isGetro {
		p = mergeDetail(p, gm)
		useBody = false
	} else if cs := parseJSONLD(resp.Body, base, true); len(cs) > 0 {
		if m, ok, ambig := matchJSONLD(cs, p); ok {
			if s.SkipJSONLD {
				m.Text = ""
			}
			p = mergeDetail(p, m)
		} else {
			tryPageTitle = !ambig
		}
	} else {
		useBody = true
		tryPageTitle = true
	}
	if useBody {
		if raw := extractBodyText(resp.Body, s.Content, true); listing.PlainText(raw) != "" {
			p.Text = raw
			p.TextState = listing.TextFull
		}
	}
	if p.Text == "" {
		if _, m, gerr := GreenhouseJob(ctx, f, p.URL); gerr == nil {
			p = mergeDetail(p, m)
		}
	}
	if tryPageTitle && p.Company == "" {
		if co := companyFromPageTitle(resp.Body); co != "" {
			p.Company = co
		}
	}
	p.ApplyURL = cmp.Or(p.ApplyURL, ApplyLink(resp.Body, base))
	return p, nil
}

type anchor struct{ href, text string }

func anchors(body []byte, base string) (out []anchor) {
	doc, _ := xhtml.Parse(bytes.NewReader(body))
	htmlWalk(doc, func(n *xhtml.Node) bool {
		for _, a := range n.Attr {
			if n.Data == "a" && a.Key == "href" {
				out = append(out, anchor{resolveURL(a.Val, base), firstText(n, func(c *xhtml.Node) bool { return c == n })})
			}
		}
		return true
	})
	return out
}

func ApplyLink(body []byte, base string) string {
	var apply string
	for _, a := range anchors(body, base) {
		if c, ok := ConcreteATS(a.href); ok {
			return c
		}
		if apply == "" && strings.HasPrefix(strings.ToLower(a.text), "apply") {
			apply = ApplyAddress(a.href, base)
		}
	}
	return apply
}

type Blocker interface{ Block() []Attr }

func PageLinks(body []byte, base string) (apply string, links []string, text string) {
	apply = ApplyLink(body, base)
	u, _ := url.Parse(base)
	mod, site := For(u)
	attrs := site.Content
	if b, ok := mod.(Blocker); ok {
		attrs = b.Block()
	}
	block := extractBodyText(body, attrs, false)
	for _, a := range anchors([]byte(block), base) {
		if strings.HasPrefix(a.href, "http") && !slices.Contains(links, a.href) {
			links = append(links, a.href)
		}
	}
	return apply, links, listing.PlainText(block)
}

func ApplyAddress(raw, base string) string {
	canon, err := listing.Canonical(raw)
	u, _ := url.Parse(canon)
	b, berr := url.Parse(base)
	path := strings.Trim(u.Path, "/")
	role := Role(u.Hostname())
	if err != nil || berr != nil || path == "" || role == "aggregator" || role == "ats" && !strings.Contains(path, "/") || registrable(u.Hostname()) == registrable(b.Hostname()) {
		return ""
	}
	for _, m := range apiModules {
		if o, ok := m.(interface{ owns(*url.URL) bool }); ok && o.owns(u) {
			return ""
		}
	}
	return canon
}

func registrable(host string) string {
	host = strings.ToLower(host)
	d, _ := publicsuffix.EffectiveTLDPlusOne(host)
	return cmp.Or(d, host)
}

func mergeDetail(p, m listing.Posting) listing.Posting {
	if m.Text != "" {
		p.Text = m.Text
		p.TextState = listing.TextFull
	}
	for _, kv := range [][2]*string{{&p.Company, &m.Company}, {&p.Location, &m.Location}} {
		if isPlaceholderPlace(*kv[0]) {
			*kv[0] = *kv[1]
		}
	}
	if isPlaceholderPlace(p.Location) {
		p.Location = ""
	}
	if p.Published.IsZero() && !m.Published.IsZero() {
		p.Published, p.PublishedBasis = m.Published, m.PublishedBasis
	}
	if p.Expires.IsZero() && !m.Expires.IsZero() {
		p.Expires = m.Expires
	}
	for k, v := range m.Fields {
		if p.Fields == nil {
			p.Fields = make(map[string]string)
		}
		if p.Fields[k] == "" {
			p.Fields[k] = v
		}
	}
	return p
}

func gemJobPost(ctx context.Context, f fetch.Fetcher, u *url.URL, p listing.Posting) (listing.Posting, bool, error) {
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if !strings.EqualFold(u.Hostname(), "jobs.gem.com") || len(parts) != 2 {
		return p, false, nil
	}
	var post struct {
		Content string `json:"content"`
		Offices []struct {
			Location struct {
				Name string `json:"name"`
			} `json:"location"`
		} `json:"offices"`
	}
	err := fetchJSON(ctx, f, "https://api.gem.com/job_board/v0/"+parts[0]+"/job_posts/"+parts[1], &post)
	if errors.Is(err, fetch.ErrNotFound) || errors.Is(err, ErrNothingRecognised) {
		return p, true, nil
	}
	if err == nil && trim(post.Content) != "" {
		p.Text, p.TextState = post.Content, listing.TextFull
		var places []string
		for _, o := range post.Offices {
			places = append(places, trim(o.Location.Name))
		}
		if loc := strings.Join(places, " · "); !isPlaceholderPlace(loc) {
			p.Location = loc
		}
	}
	return p, true, err
}
