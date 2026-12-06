package answer

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/text"
)

//go:embed phrasings.yaml
var phrasingsYAML []byte

var vocab = func() (v struct {
	phrases     map[string]string
	named       map[string][]string
	contains    map[string][]string
	leads       []string
	consent     []string
	residence   []string
	sensitive   map[string]bool
	drafted     map[string]bool
	ethnicity   []string
	raceOptions []string
	generic     []string
	controls    map[string]bool
	followOn    []string
	companyWord map[string]bool
	condition   *regexp.Regexp
	employer    *regexp.Regexp
	applied     *regexp.Regexp
	openings    []string
	formerAsks  []string
	verbGap     map[string]int
	appliedCue  []string
	auxiliary   map[string]bool
}) {
	var raw struct {
		Leads            []string
		Consent          []string
		Residence        []string
		Loose            []string
		Sensitive        []string
		Drafted          []string
		FollowOn         []string `yaml:"follow_on"`
		Conditions       []string
		CompanyWords     []string `yaml:"company_words"`
		EmployerLeads    []string `yaml:"employer_leads"`
		AppliedLeads     []string `yaml:"applied_leads"`
		AppliedCues      []string `yaml:"applied_cues"`
		Openings         []string
		FormerAsks       []string       `yaml:"former_asks"`
		UserVerbs        map[string]int `yaml:"user_verbs"`
		Auxiliaries      []string
		EthnicityOptions []string `yaml:"ethnicity_options"`
		RaceOptions      []string `yaml:"race_options"`
		Generic          []string
		Controls         []string
		Contains         map[string][]string
		Keys             map[string][]string
	}
	if err := yaml.Unmarshal(phrasingsYAML, &raw); err != nil {
		panic("answer: load phrasings.yaml: " + err.Error())
	}
	norms := func(list []string) (out []string) {
		for _, w := range list {
			out = append(out, " "+text.Key(w)+" ")
		}
		return out
	}
	v.phrases, v.named = map[string]string{}, map[string][]string{}
	for key, list := range raw.Keys {
		for _, p := range list {
			n := text.Key(p)
			if !slices.Contains(raw.Loose, n) {
				v.named[key] = append(v.named[key], " "+n+" ")
			}
			if other, dup := v.phrases[n]; dup {
				panic(fmt.Sprintf("answer: phrasing %q is under %s and %s", p, other, key))
			}
			v.phrases[n] = key
		}
	}
	v.contains = map[string][]string{}
	for key, list := range raw.Contains {
		v.contains[key] = norms(list)
	}
	v.leads, v.consent, v.residence = norms(raw.Leads), norms(raw.Consent), norms(raw.Residence)
	v.ethnicity, v.raceOptions = norms(raw.EthnicityOptions), norms(raw.RaceOptions)
	v.sensitive, v.drafted = map[string]bool{}, map[string]bool{}
	for _, k := range raw.Sensitive {
		v.sensitive[k] = true
	}
	for _, k := range raw.Drafted {
		v.drafted[k] = true
	}
	v.generic = raw.Generic
	v.followOn = norms(raw.FollowOn)
	v.companyWord = map[string]bool{}
	for _, w := range raw.CompanyWords {
		v.companyWord[text.Key(w)] = true
	}
	alternatives := func(list []string) string {
		sorted := slices.SortedFunc(slices.Values(list), func(a, b string) int { return len(b) - len(a) })
		for i, p := range sorted {
			sorted[i] = strings.ReplaceAll(regexp.QuoteMeta(p), " ", `\s+`)
		}
		return strings.Join(sorted, "|")
	}
	v.condition = regexp.MustCompile(`(?i)^\s*(?:` + alternatives(raw.Conditions) + `)\s+([^,]+)`)
	v.employer = regexp.MustCompile(`(?is)\b(` + alternatives(raw.EmployerLeads) + `)\b\s*(.*)$`)
	v.applied = regexp.MustCompile(`(?is)\b(` + alternatives(raw.AppliedLeads) + `)\b\s*(.*)$`)
	for _, o := range raw.Openings {
		v.openings = append(v.openings, text.Key(o))
	}
	for _, a := range raw.FormerAsks {
		v.formerAsks = append(v.formerAsks, " "+text.Key(a))
	}
	v.verbGap = raw.UserVerbs
	v.appliedCue = norms(raw.AppliedCues)
	v.auxiliary = map[string]bool{}
	for _, w := range raw.Auxiliaries {
		v.auxiliary[w] = true
	}
	v.controls = map[string]bool{}
	for _, c := range raw.Controls {
		v.controls[text.Key(c)] = true
	}
	return v
}()

func AsksResidence(label string) bool {
	return containsAny(" "+text.Key(label)+" ", vocab.residence)
}

func containsAny(padded string, phrases []string) bool {
	return slices.ContainsFunc(phrases, func(p string) bool { return strings.Contains(padded, p) })
}

func KeyOf(label, kind string, options []string) string {
	padded := " " + text.Key(text.SplitCamelCase(label)) + " "
	found := map[string]bool{}
	var sensitive []string
	for key, list := range vocab.contains {
		if containsAny(padded, list) {
			found[key] = true
			if vocab.sensitive[key] {
				sensitive = append(sensitive, key)
			}
		}
	}
	switch {
	case len(sensitive) == 1:
		return sensitive[0]
	case len(sensitive) > 1:
		if len(sensitive) == 2 && found["race"] && found["ethnicity"] {
			joined := " " + text.Key(strings.Join(options, " ")) + " "
			if containsAny(joined, vocab.ethnicity) && !containsAny(joined, vocab.raceOptions) {
				return "ethnicity"
			}
			return "race"
		}
		return "sensitive"
	}
	n := strings.TrimSpace(padded)
	for {
		if key, ok := vocab.phrases[n]; ok {
			return key
		}
		rest, stripped := "", false
		for _, l := range vocab.leads {
			if r, ok := strings.CutPrefix(" "+n, l); ok {
				rest, stripped = strings.TrimSpace(r), true
				break
			}
		}
		if !stripped {
			break
		}
		n = rest
	}
	if (kind == formread.KindChoice || kind == formread.KindMultipleChoice || kind == formread.KindYesNo) && containsAny(padded, vocab.consent) {
		return "consent"
	}
	switch {
	case found["how_heard"]:
		return "how_heard"
	case found["sponsorship"]:
		return "sponsorship"
	case found["work_authorization"]:
		return "work_authorization"
	}
	return ""
}

func IsSensitiveKey(key string) bool {
	return vocab.sensitive[key]
}

func IsSensitiveLabel(label string) bool {
	return IsSensitiveKey(KeyOf(label, "", nil))
}

func isChoice(kind string, options []string) bool {
	return len(options) > 0 || kind == formread.KindChoice || kind == formread.KindMultipleChoice
}

func pick(kind string, options []string, vals []Value) ([]string, bool) {
	multi := kind == formread.KindMultipleChoice
	if !multi && len(vals) != 1 {
		return nil, false
	}
	var picked []string
	for _, v := range vals {
		if o, ok := matchOption(options, v); ok {
			picked = append(picked, o)
		}
	}
	return picked, len(picked) > 0
}

func matchOption(options []string, v Value) (string, bool) {
	var wants []string
	for _, w := range append([]string{v.Text}, v.Match...) {
		if n := text.Key(w); n != "" {
			wants = append(wants, n)
		}
	}
	for _, prefix := range []bool{false, true} {
		for _, o := range options {
			n := text.Key(o)
			for _, w := range wants {
				if n == w || (prefix && strings.HasPrefix(n, w+" ")) {
					return o, true
				}
			}
		}
	}
	return "", false
}

func joinTexts(vals []Value) string {
	texts := make([]string, len(vals))
	for i, v := range vals {
		texts[i] = v.Text
	}
	return strings.Join(texts, ", ")
}

func ProperName(phrase string) bool {
	for i, w := range strings.Fields(phrase) {
		if r := []rune(w)[0]; !unicode.IsUpper(r) && (i == 0 || (w != "of" && w != "and" && w != "the")) {
			return false
		}
	}
	return true
}
