package places

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/sifty-works/sifty-server/internal/text"
)

//go:embed places.yaml
var VocabBytes []byte

type ReferenceCountry struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

type ReferenceRegion struct {
	Code      string   `json:"code"`
	Name      string   `json:"name"`
	Size      int      `json:"size"`
	Aliases   []string `json:"aliases"`
	Countries []string `json:"countries"`
}

type ReferenceTimeZoneBand struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type vocabulary struct {
	Countries, Territories []struct {
		Code, Name     string
		Aliases, Bands []string
	}
	Regions []struct {
		Code, Name         string
		Aliases, Countries []string
	}
	Worldwide, Ignore, Prefixes, Qualifiers, Separators []string
	Cities                                              map[string][]string
	States                                              []string
	StateNames                                          []string `yaml:"state_names"`
	Bands                                               []struct {
		Code, Label string
		Min, Max    float64
	}
	Abbreviations map[string]float64
}

var (
	vocab       = mustLoad()
	index       = map[string][]string{}
	ignored     = map[string]bool{}
	cityIndex   = map[string]string{}
	bandsOf     = map[string][]string{}
	splitRe     *regexp.Regexp
	abbrevRe    *regexp.Regexp
	compoundRe  *regexp.Regexp
	plusMinusRe = regexp.MustCompile(`^\s*±\s*\d+(?:\.\d+)?`)
	offsetRe    = regexp.MustCompile(`(?i)(?:UTC|GMT)\s*([+\-])\s*(\d{1,2})(?::(\d{2}))?`)
	widenRe     = regexp.MustCompile(`(?i)(?:±|[+\-]/?[+\-]?)\s*(\d+(?:\.\d+)?)\s*h(?:ours?)?`)
	countries   []ReferenceCountry
	regions     []ReferenceRegion
	bands       []ReferenceTimeZoneBand
)

func mustLoad() vocabulary {
	var v vocabulary
	if err := yaml.Unmarshal(VocabBytes, &v); err != nil {
		panic(fmt.Sprintf("places: load places.yaml: %v", err))
	}
	return v
}

func init() {
	add := func(key string, cs []string) {
		if k := strings.ToLower(strings.TrimSpace(key)); k != "" && index[k] == nil {
			index[k] = cs
		}
	}
	for _, w := range vocab.Worldwide {
		add(w, []string{})
	}
	for _, r := range vocab.Regions {
		for _, k := range append([]string{r.Code, r.Name}, r.Aliases...) {
			add(k, r.Countries)
		}
		regions = append(regions, ReferenceRegion{r.Code, r.Name, len(r.Countries), r.Aliases, r.Countries})
	}
	for i, c := range append(vocab.Countries, vocab.Territories...) {
		for _, k := range append([]string{c.Code, c.Name}, c.Aliases...) {
			add(k, []string{c.Code})
		}
		bandsOf[c.Code] = c.Bands
		if i < len(vocab.Countries) {
			countries = append(countries, ReferenceCountry{c.Code, c.Name})
		}
	}
	for code, names := range vocab.Cities {
		for _, n := range names {
			cityIndex[strings.ToLower(n)] = code
		}
	}
	for _, w := range vocab.Ignore {
		ignored[w] = true
	}
	var seps, abbrevs []string
	for _, s := range vocab.Separators {
		if strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz") {
			s = `\s` + regexp.QuoteMeta(s) + `\s`
		} else {
			s = regexp.QuoteMeta(s)
		}
		seps = append(seps, s)
	}
	splitRe = regexp.MustCompile(`(?i)` + strings.Join(seps, "|"))
	for k := range vocab.Abbreviations {
		abbrevs = append(abbrevs, k)
	}
	sort.Slice(abbrevs, func(i, j int) bool { return len(abbrevs[i]) > len(abbrevs[j]) })
	var compounds []string
	for k := range index {
		if strings.Contains(k, " and ") {
			compounds = append(compounds, regexp.QuoteMeta(k))
		}
	}
	sort.Slice(compounds, func(i, j int) bool { return len(compounds[i]) > len(compounds[j]) })
	compoundRe = regexp.MustCompile(`(?i)\b(?:` + strings.Join(compounds, "|") + `)\b`)
	abbrevRe = regexp.MustCompile(`(?i)\b(` + strings.Join(abbrevs, "|") + `)\b`)
	for _, b := range vocab.Bands {
		bands = append(bands, ReferenceTimeZoneBand{b.Code, b.Label})
	}
}

func Countries() []ReferenceCountry { return countries }

func Regions() []ReferenceRegion { return regions }

func Bands() []ReferenceTimeZoneBand { return bands }

type Place struct {
	Worldwide bool
	Countries []string
	Cities    []string
}

func (p Place) Known() bool { return p.Worldwide || len(p.Countries) > 0 }

func Resolve(label string) Place {
	if cs, ok := lookup(label); ok {
		return Place{Worldwide: len(cs) == 0, Countries: cs}
	}
	var p Place
	seen := map[string]bool{}
	parts := splitLabel(label)
	for i, part := range parts {
		low := strings.ToLower(part)
		if seen[low] || ignored[low] {
			continue
		}
		seen[low] = true
		cs, ok := lookup(part)
		if code, city := cityOf(parts[max(i-1, 0)]); i > 0 && len(parts[i-1]) > 2 && IsState(part) && !HasCountries(parts[i-1]) && (!city || code == "US") {
			cs, ok = []string{"US"}, true
		}
		switch {
		case !ok:
			p.Cities = append(p.Cities, part)
		case len(cs) == 0:
			p.Worldwide = true
		default:
			for _, c := range cs {
				if !slices.Contains(p.Countries, c) {
					p.Countries = append(p.Countries, c)
				}
			}
		}
	}
	named := len(p.Countries) > 0
	for _, c := range p.Cities {
		if code, city := cityOf(c); city && !named && !slices.Contains(p.Countries, code) {
			p.Countries = append(p.Countries, code)
		}
	}
	if len(p.Countries) > 0 || len(p.Cities) > 0 {
		p.Worldwide = false
	}
	return p
}

func cityOf(label string) (string, bool) {
	code, ok := cityIndex[strings.ToLower(strings.TrimSpace(label))]
	return code, ok && unicode.IsUpper([]rune(strings.TrimSpace(label))[0])
}

func CountryName(code string) (string, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	for _, c := range vocab.Countries {
		if c.Code == code {
			return c.Name, true
		}
	}
	return "", false
}

func IsCity(label string) bool {
	_, ok := cityOf(label)
	return ok
}

func IsState(token string) bool { return slices.Contains(vocab.States, strings.TrimSpace(token)) }

func IsUSState(token string) bool { return IsState(token) || slices.Contains(vocab.StateNames, token) }

func Recognised(label string) bool {
	if _, ok := lookup(label); ok {
		return true
	}
	known := false
	for i, part := range splitLabel(label) {
		low := strings.ToLower(part)
		if ignored[low] || i > 0 && known && IsState(part) {
			continue
		}
		if _, ok := lookup(part); !ok {
			if _, city := cityIndex[low]; !city || !unicode.IsUpper([]rune(part)[0]) {
				return false
			}
		}
		known = true
	}
	return known
}

func HasCountries(label string) bool {
	cs, ok := lookup(label)
	return ok && len(cs) > 0
}

func Compounds(text string) [][]int { return compoundRe.FindAllStringIndex(text, -1) }

func Codes(name string) []string {
	cs, _ := lookup(name)
	return cs
}

func BandsOf(cs []string) []string {
	has := map[string]bool{}
	for _, c := range cs {
		for _, b := range bandsOf[strings.ToUpper(c)] {
			has[b] = true
		}
	}
	var out []string
	for _, b := range vocab.Bands {
		if has[b.Code] {
			out = append(out, b.Code)
		}
	}
	return out
}

func ZoneBands(text string) []string {
	widen := 0.0
	if m := widenRe.FindStringSubmatch(text); m != nil {
		widen, _ = strconv.ParseFloat(m[1], 64)
		text = widenRe.ReplaceAllString(text, " ")
	}
	var off float64
	if m := offsetRe.FindStringSubmatch(text); m != nil {
		h, _ := strconv.ParseFloat(m[2], 64)
		mins, _ := strconv.ParseFloat("0"+m[3], 64)
		off = h + mins/60
		if m[1] == "-" {
			off = -off
		}
	} else if m := abbrevRe.FindString(text); m != "" {
		off = vocab.Abbreviations[strings.ToUpper(m)]
	} else {
		return nil
	}
	var out []string
	for _, b := range vocab.Bands {
		if off-widen <= b.Max && off+widen >= b.Min {
			out = append(out, b.Code)
		}
	}
	return out
}

func ZoneMention(text string) (start, end int, ok bool) {
	loc := offsetRe.FindStringIndex(text)
	if loc == nil {
		for _, l := range abbrevRe.FindAllStringIndex(text, -1) {
			if m := text[l[0]:l[1]]; m == strings.ToUpper(m) {
				loc = l
				break
			}
		}
	}
	if loc == nil {
		return 0, 0, false
	}
	start, end = loc[0], loc[1]
	if w := widenRe.FindStringIndex(text[end:]); w != nil && strings.TrimSpace(text[end:end+w[0]]) == "" {
		end += w[1]
	} else if w := plusMinusRe.FindStringIndex(text[end:]); w != nil {
		end += w[1]
	}
	return start, end, true
}

func lookup(part string) ([]string, bool) {
	s := strings.TrimSpace(part)
	var forms []string
	for _, f := range append([]string{s}, stripPrefixes(s)...) {
		forms = append(forms, f)
		for _, q := range vocab.Qualifiers {
			if len(f) > len(q) && strings.EqualFold(f[len(f)-len(q):], q) {
				forms = append(forms, f[:len(f)-len(q)])
			}
		}
	}
	for _, f := range forms {
		if cs, ok := index[strings.ToLower(strings.TrimSpace(f))]; ok {
			return cs, true
		}
	}
	return nil, false
}

func stripPrefixes(s string) []string {
	var out []string
	for _, p := range vocab.Prefixes {
		if len(s) > len(p) && strings.EqualFold(s[:len(p)], p) && (s[len(p)] == ' ' || s[len(p)] == '\t') {
			out = append(out, strings.TrimSpace(s[len(p):]))
		}
	}
	return out
}

func splitLabel(label string) []string {
	var groups []string
	var outside strings.Builder
	depth, start := 0, 0
	for i, r := range label {
		switch {
		case r == '(':
			if depth == 0 {
				start = i + 1
			}
			depth++
		case r == ')' && depth > 0:
			if depth--; depth == 0 {
				groups = append(groups, label[start:i])
			}
		case depth == 0:
			outside.WriteRune(r)
		}
	}
	var parts []string
	for _, g := range append(groups, outside.String()) {
		for _, p := range splitRe.Split(g, -1) {
			if p = strings.TrimSpace(p); p != "" {
				parts = append(parts, pieces(p)...)
			}
		}
	}
	return parts
}

func pieces(part string) []string {
	if _, ok := lookup(part); ok || IsCity(part) {
		return []string{part}
	}
	var out []string
	if i := strings.LastIndexByte(part, ' '); i > 2 && len(part)-i == 3 && (IsState(part[i+1:]) || IsCity(part[:i])) && strings.ToUpper(part[i+1:]) == part[i+1:] {
		out = []string{part[:i], part[i+1:]}
	} else {
		out = strings.Split(part, "-")
	}
	for i := range out {
		out[i] = strings.TrimSpace(out[i])
	}
	if len(out) > 1 && slices.ContainsFunc(out, func(p string) bool {
		_, ok := lookup(p)
		return ok && (len(p) > 2 || strings.ToUpper(p) == p) || IsCity(p) || IsState(p)
	}) {
		if out[0] == "US" {
			return append(out[:1], slices.DeleteFunc(out[1:], IsState)...)
		}
		return out
	}
	return []string{part}
}

const Separator = " · "

const Worldwide = "Worldwide"

func Missing(labels []string) (out []string) {
	var have []string
	for _, l := range labels {
		if name, ok := CountryName(l); ok {
			l = name
		}
		have = append(have, Resolve(l).Countries...)
	}
	for _, c := range countries {
		if !slices.Contains(have, c.Code) {
			out = append(out, c.Name)
		}
	}
	return out
}

func Short(locations []string) (shown, full string) {
	if missing := Missing(locations); len(missing) == 0 || len(locations) == 1 && locations[0] == Worldwide {
		return "Anywhere", ""
	} else if len(missing) <= 5 {
		return "Anywhere except " + strings.Join(missing, ", "), ""
	}
	joined := strings.Join(locations, Separator)
	if len(locations) <= 3 {
		return joined, ""
	}
	return strings.Join(locations[:2], Separator) + fmt.Sprintf(" +%d more", len(locations)-2), joined
}

func Names(labels []string) string {
	var names []string
	for _, l := range labels {
		name := l
		switch p := Resolve(l); {
		case len(p.Countries) == 1:
			if n, ok := CountryName(p.Countries[0]); ok {
				name = n
			}
		case len(p.Countries) > 1:
			if at := slices.IndexFunc(regions, func(r ReferenceRegion) bool { return slices.Equal(r.Countries, p.Countries) }); at >= 0 {
				name = regions[at].Name
			}
		}
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return strings.Join(names, " or ")
}

func FreeMovement(codes []string) []string {
	zone := slices.Concat(Codes("EEA"), []string{"CH"})
	if !slices.ContainsFunc(codes, func(c string) bool { return slices.Contains(zone, c) }) {
		return codes
	}
	out := slices.Clone(codes)
	for _, c := range zone {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

type Authorization struct {
	Country  string
	Eligible bool
}

func Authorized(auths []Authorization, codes []string) (eligible, listed bool) {
	for _, a := range auths {
		covers := Codes(a.Country)
		if a.Eligible {
			covers = FreeMovement(covers)
		}
		if !slices.ContainsFunc(covers, func(c string) bool {
			return slices.ContainsFunc(codes, func(x string) bool {
				return strings.EqualFold(strings.TrimSpace(c), strings.TrimSpace(x))
			})
		}) {
			continue
		}
		if a.Eligible {
			return true, true
		}
		listed = true
	}
	return false, listed
}

func RelocatesTo(chosen, countries []string) bool {
	return slices.ContainsFunc(chosen, func(t string) bool {
		return slices.ContainsFunc(Codes(t), func(c string) bool {
			return slices.ContainsFunc(countries, func(x string) bool {
				return strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(c))
			})
		})
	})
}

func Covered(have []Authorization) func(codes []string) (all, any bool) {
	return func(codes []string) (all, any bool) {
		all = len(codes) > 0
		for _, c := range codes {
			if eligible, _ := Authorized(have, []string{c}); eligible {
				any = true
			} else {
				all = false
			}
		}
		return all, any
	}
}

func CountriesIn(label string) (codes []string) {
	words := strings.Fields(label)
	for i := 0; i < len(words); i++ {
		for n := min(4, len(words)-i); n > 0; n-- {
			phrase := strings.Trim(strings.Join(words[i:i+n], " "), `?,;:!"'()`)
			cs := Codes(phrase)
			if len(cs) == 0 {
				phrase = strings.TrimSuffix(phrase, ".")
				cs = Codes(phrase)
			}
			if len(cs) == 0 || !text.ProperName(phrase) || (len(strings.ReplaceAll(phrase, ".", "")) <= 3 && phrase != strings.ToUpper(phrase)) {
				continue
			}
			codes = append(codes, cs...)
			i += n - 1
			break
		}
	}
	return codes
}
