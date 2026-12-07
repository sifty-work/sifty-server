package locate

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/sifty-works/sifty-server/internal/fetch"
)

const (
	WayWikidata   = "wikidata"
	wikidataAgent = "Sifty/1.0 (https://github.com/sifty-work/sifty-server)"
)

type wikidataReply struct {
	Error  json.RawMessage
	Search *[]struct {
		ID    string
		Match struct{ Text string }
	}
	Entities map[string]struct {
		Claims struct {
			P856 []struct {
				Mainsnak struct{ Datavalue struct{ Value string } }
			}
		}
	}
}

func (f Finder) wikidataGet(ctx context.Context, params url.Values) (reply wikidataReply, ok bool) {
	params.Set("maxlag", "5")
	params.Set("format", "json")
	resp, err := f.Fetcher.Get(ctx, "https://www.wikidata.org/w/api.php?"+params.Encode(), fetch.Opt{Accept: "application/json", Agent: wikidataAgent, Timeout: quickTimeout})
	return reply, err == nil && json.Unmarshal(resp.Body, &reply) == nil && reply.Error == nil
}

func (f Finder) fromWikidata(ctx context.Context, v Vacancy) (Link, bool) {
	addr, reason := f.wikidataSite(ctx, v)
	var link Link
	if addr != "" {
		switch link = f.site(ctx, v, addr, nil, true); {
		case link.URL != "":
			link.Way, reason = WayWikidata, "found"
		case link.Email != "":
			reason = "email"
		default:
			reason = "no job link"
		}
	}
	if ctx.Err() != nil && link == (Link{}) && (reason == "unavailable" || reason == "no job link") {
		reason = "deadline"
	}
	if f.Log != nil {
		f.Log.Info("employer page: company website", "vacancy", v.ID, "reason", reason)
	}
	return link, addr != ""
}

func (f Finder) wikidataSite(ctx context.Context, v Vacancy) (site, reason string) {
	company := companyKey(v.Company)
	if company == "" {
		return "", "no item"
	}
	found, ok := f.wikidataGet(ctx, url.Values{"action": {"wbsearchentities"}, "search": {v.Company}, "type": {"item"}, "limit": {"5"}, "language": {"en"}})
	if !ok || found.Search == nil {
		return "", "unavailable"
	}
	var ids []string
	for _, m := range *found.Search {
		if companyKey(m.Match.Text) == company {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return "", "no item"
	}
	got, ok := f.wikidataGet(ctx, url.Values{"action": {"wbgetentities"}, "ids": {strings.Join(ids, "|")}, "props": {"claims"}})
	if !ok || got.Entities == nil {
		return "", "unavailable"
	}
	listed, hosts := false, map[string]bool{}
	for _, id := range ids {
		for _, c := range got.Entities[id].Claims.P856 {
			listed = true
			u, err := url.Parse(c.Mainsnak.Datavalue.Value)
			if err != nil || u.Scheme != "http" && u.Scheme != "https" || !f.own(u.Hostname(), v.Company) {
				continue
			}
			if host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www."); !hosts[host] {
				hosts[host], site = true, u.Scheme+"://"+u.Host+"/"
			}
		}
	}
	switch {
	case len(hosts) == 1:
		return site, ""
	case len(hosts) > 1:
		return "", "several websites"
	case listed:
		return "", "not own host"
	}
	return "", "no website"
}
