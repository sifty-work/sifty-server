package source

import (
	"cmp"
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/sifty-works/sifty-server/internal/config"
	"gopkg.in/yaml.v3"
)

//go:embed sites.yaml
var embeddedSites []byte

type knownSite struct {
	mod  Module
	site Site
	role string
}

type siteEntry struct {
	Host   string `yaml:"host"`
	Module string `yaml:"module"`
	Role   string `yaml:"role"`
	Site   `yaml:",inline"`
}

type sitesFile struct {
	Sites []siteEntry `yaml:"sites"`
}

var knownSiteModules = map[string]Module{}

var sitesByHost map[string]knownSite

func init() {
	for _, p := range pageParsers {
		if p.name != "" {
			knownSiteModules[p.name] = &pageModule{p}
		}
	}
	knownSiteModules[srcBraintrust.Name()] = srcBraintrust
	entries, err := parseSites(embeddedSites)
	if err != nil {
		panic("source: cannot parse embedded sites.yaml: " + err.Error())
	}
	sitesByHost = buildSiteMap(entries)
}

type SitesRefused struct{ Reason string }

func (e SitesRefused) Error() string { return e.Reason }

func parseSites(data []byte) ([]siteEntry, error) {
	var f sitesFile
	if err := yaml.Unmarshal(data, &f); err != nil {
		return nil, SitesRefused{"It is not a valid site descriptions file."}
	}
	seen := make(map[string]bool, len(f.Sites))
	for _, e := range f.Sites {
		if strings.TrimSpace(e.Host) == "" {
			return nil, SitesRefused{"A site has no host."}
		}
		if seen[e.Host] {
			return nil, SitesRefused{fmt.Sprintf("The host %s is listed twice.", e.Host)}
		}
		seen[e.Host] = true
		if !slices.Contains([]string{"", "ats", "aggregator"}, e.Role) {
			return nil, SitesRefused{fmt.Sprintf("The host %s names an unknown role %s.", e.Host, e.Role)}
		}
		if _, ok := knownSiteModules[e.Module]; !ok && (e.Module != "" || e.Role == "") {
			return nil, SitesRefused{fmt.Sprintf("The host %s names an unknown module %s.", e.Host, e.Module)}
		}
		if e.LinkPattern != "" {
			if _, err := regexp.Compile(e.LinkPattern); err != nil {
				return nil, SitesRefused{fmt.Sprintf("The host %s has a link pattern that is not a valid regular expression.", e.Host)}
			}
		}
	}
	return f.Sites, nil
}

func buildSiteMap(entries []siteEntry) map[string]knownSite {
	m := make(map[string]knownSite, len(entries))
	for _, e := range entries {
		m[e.Host] = knownSite{mod: knownSiteModules[e.Module], site: e.Site, role: cmp.Or(e.Role, "aggregator")}
	}
	return m
}

func Role(host string) string {
	for h := strings.ToLower(host); h != ""; {
		if k, ok := sitesByHost[h]; ok {
			return k.role
		}
		_, h, _ = strings.Cut(h, ".")
	}
	return ""
}

func Roles() []string {
	out := make([]string, 0, len(sitesByHost))
	for h, k := range sitesByHost {
		out = append(out, h+" "+k.role)
	}
	sort.Strings(out)
	return out
}

func LoadSites(overridePath string) (broken string, err error) {
	return config.LoadOverride(overridePath, func(data []byte) error {
		entries, err := parseSites(data)
		if err != nil {
			return err
		}
		base, _ := parseSites(embeddedSites)
		sitesByHost = buildSiteMap(append(base, entries...))
		return nil
	})
}
