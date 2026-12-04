package fit

import (
	"fmt"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/facts"
	"github.com/sifty-works/sifty-server/internal/places"
	"github.com/sifty-works/sifty-server/internal/skills"
	"github.com/sifty-works/sifty-server/internal/text"
)

type ProfileView struct {
	Goals          candidate.GoalsView
	Authorizations []candidate.WorkAuthorization
	Languages      []candidate.Language
	Rates          map[string]float64 `json:"-"`
	Skills         []candidate.Skill
	AbsentSkills   []candidate.AbsentSkill
	Confirmed      []candidate.ConfirmedFact
	DerivedYears   candidate.DerivedYears
	Assumed        map[string]skills.Assumption
	Known          map[string]bool
	Today          time.Time `json:"-"`
}

type RequirementLine struct {
	Index    int      `json:"index"`
	Text     string   `json:"text"`
	Alts     []string `json:"alts,omitempty"`
	Level    string   `json:"level"`
	Verdict  string   `json:"verdict"`
	Evidence string   `json:"evidence,omitempty"`
}

type SkillHave struct {
	Name    string `json:"name"`
	Have    string `json:"have,omitempty"`
	Assumed bool   `json:"assumed,omitempty"`
	From    string `json:"from,omitempty"`
}

type SkillEntry struct {
	Skills   []SkillHave `json:"skills"`
	Demand   string      `json:"demand"`
	Lines    []string    `json:"lines"`
	Verdict  string      `json:"verdict"`
	Counts   string      `json:"-"`
	Required bool        `json:"-"`
	Index    int         `json:"-"`
}

type Open struct {
	Index  int
	Text   string
	Level  string
	Skills []string
}

type Rules struct {
	Weights, Rates map[string]float64
	OnlyWhenStated []string `json:"-"`
}

const na = -1.0

const (
	Scored  = "scored"
	NoText  = "no_text"
	NoGoals = "no_goals"
	NoFacts = "no_facts"
)

var Texts = map[string]string{
	"":      "Not compared yet",
	NoText:  "Full job description is unavailable",
	NoGoals: "Your profile states no goals to compare",
	NoFacts: "Nothing the vacancy states can be compared with your goals",
}

const (
	StrongFrom  = 75
	PartialFrom = 55

	CapBroken   = 15
	CapWeak     = 40
	CapUnmarked = StrongFrom - 1

	UnknownUtility = 0.5
	UnknownShare   = 0.5
	nearMinimum    = 0.9
)

type Criterion struct {
	Name       string
	Weight     float64
	Strictness Strictness
	Verdict
}

type Tile struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Full    string `json:"full,omitempty"`
	Line    string `json:"line"`
	Verdict string `json:"verdict"`
	Bucket  string `json:"bucket,omitempty"`
}

const domainName = "Domain"

func FactNames() []string {
	var names []string
	for _, t := range tiles {
		names = append(names, t.name)
	}
	return append(names, domainName)
}

type factSetting struct {
	Name           string `json:"name"`
	OnlyWhenStated bool   `json:"onlyWhenStated"`
}

type vacancyPageResp struct {
	Facts []factSetting `json:"facts"`
}

func vacancyPage(store *config.Store) vacancyPageResp {
	var out vacancyPageResp
	for _, name := range FactNames() {
		out.Facts = append(out.Facts, factSetting{name, slices.Contains(store.Get().OnlyWhenStated, name)})
	}
	return out
}

func VacancyPageHandler(store func() *config.Store) func(*http.Request, struct{}) (vacancyPageResp, error) {
	return func(*http.Request, struct{}) (vacancyPageResp, error) { return vacancyPage(store()), nil }
}

func PatchVacancyPageHandler(store func() *config.Store) func(*http.Request, factSetting) (vacancyPageResp, error) {
	return func(_ *http.Request, req factSetting) (vacancyPageResp, error) {
		if !slices.Contains(FactNames(), req.Name) {
			return vacancyPageResp{}, apperr.Invalid{Message: "The vacancy page has no fact called " + req.Name + "."}
		}
		err := store().Update(func(c *config.Config) error {
			c.OnlyWhenStated = slices.DeleteFunc(slices.Clone(c.OnlyWhenStated), func(n string) bool { return n == req.Name })
			if req.OnlyWhenStated {
				c.OnlyWhenStated = append(c.OnlyWhenStated, req.Name)
			}
			return nil
		})
		return vacancyPage(store()), err
	}
}

type Fit struct {
	State        string
	Score        int
	Bucket       string
	Text         string
	Criteria     []Criterion
	ScoredOn, Of int
	Reasons      []string
	Broken       bool
	Tiles        []Tile
	ReqRead      bool
	Requirements []RequirementLine
	Skills       []SkillEntry
}

func (f Fit) Open() []Open {
	var out []Open
	for _, l := range f.Requirements {
		if l.Verdict == "?" {
			out = append(out, Open{Index: l.Index, Text: l.Text, Level: l.Level})
		}
	}
	for _, e := range f.Skills {
		if e.Verdict != "?" {
			continue
		}
		at := slices.IndexFunc(out, func(o Open) bool { return o.Text == e.Lines[0] })
		if at < 0 {
			level := "preferred"
			if e.Required {
				level = "required"
			}
			out = append(out, Open{Index: e.Index, Text: e.Lines[0], Level: level})
			at = len(out) - 1
		}
		for _, s := range e.Skills {
			out[at].Skills = append(out[at].Skills, s.Name)
		}
	}
	return out
}

type Signal struct {
	Name    string
	Why     string
	Utility float64
}

var tileSignals = []struct {
	tileName      string
	signalName    string
	criterionName string
}{
	{"Money", sigPayBelowMinimum, "money"},
	{"Work authorization", sigRemoteUnavailable, "remote_restriction"},
	{"Time zone", sigTimezoneMismatch, "time_zone"},
	{"Location", sigLocationMismatch, "location"},
	{"Hours", sigHoursMismatch, "hours"},
	{"Contract", sigEngagementMismatch, "engagement"},
	{"Experience", sigExperienceMismatch, ""},
}

func (f Fit) Failed() []Signal {
	var totalWeight float64
	for _, c := range f.Criteria {
		if c.Weight > 0 && c.Outcome != Skipped && c.Strictness != Ignore {
			totalWeight += c.Weight
		}
	}
	var out []Signal
	for _, tile := range f.Tiles {
		if tile.Verdict != "✕" {
			continue
		}
		for _, ts := range tileSignals {
			if tile.Name != ts.tileName {
				continue
			}
			utility := 0.0
			if ts.criterionName != "" && totalWeight > 0 {
				for _, c := range f.Criteria {
					if c.Name == ts.criterionName && c.Outcome != Skipped && c.Strictness != Ignore {
						utility = c.Weight / totalWeight
						break
					}
				}
			}
			out = append(out, Signal{Name: ts.signalName, Why: tile.Line, Utility: utility})
			break
		}
	}
	for _, c := range f.Criteria {
		switch c.Name {
		case "requirements":
			if c.Outcome == Mismatch && c.Utility < 0.5 {
				utility := 0.0
				if totalWeight > 0 {
					utility = c.Weight / totalWeight
				}
				out = append(out, Signal{Name: sigRequirementsLow, Why: fmt.Sprintf("Requirements score %d", int(c.Utility*100)), Utility: utility})
			}
		case "role":
			if c.Outcome == Mismatch && c.Utility == 0 {
				out = append(out, Signal{Name: sigRoleMismatch, Why: c.Reason, Utility: 0})
			}
		}
	}
	return out
}

const (
	notStated = "Not stated"
	neutral   = "–"
)

var tiles = []struct {
	name      string
	criterion string
	value     func(v Vacancy, g geo) (value, full string)
}{
	{"Money", "money", moneyTile},
	{"Location", "location", locationTile},
	{"Work mode", "work_mode", func(v Vacancy, _ geo) (string, string) {
		return list(v.WorkModes, notStated), ""
	}},
	{"Contract", "engagement", contractTile},
	{"Time zone", "time_zone", timeZoneTile},
	{"Languages", "languages", languagesTile},
	{"Hours", "hours", hoursTile},
	{"Work authorization", "remote_restriction", authorizationTile},
}

func Score(p ProfileView, v Vacancy, r Rules) Fit {
	f := Fit{Bucket: "Not scored", Reasons: []string{}}
	p.Rates = r.Rates
	if v.Analysed {
		f.ReqRead = true
		f.Skills, f.Requirements = readRequirements(p, v)
		for _, e := range f.Skills {
			v.Judged = append(v.Judged, Judged{e.Required, e.Counts, strings.ReplaceAll(e.Counts, "?", "✓")})
		}
		for _, l := range f.Requirements {
			v.Judged = append(v.Judged, Judged{l.Level == "required", l.Verdict, familiar(l.Text, l.Verdict, p.Known)})
		}
	}
	var num, den float64
	var text, weak, other, unknown []string
	reqCap, reqWhy := 100, ""
	if r.Weights["requirements"] > 0 {
		reqCap, reqWhy = requiredCap(v.Judged)
	}
	weak = append(weak, reqWhy)
	capAt, base, second := reqCap, -1.0, false
	if reqCap == CapWeak {
		capAt, base = 100, 0
	}
	for _, c := range Comparers {
		s := strictnessOf(c.Name())
		cr := Criterion{Name: c.Name(), Weight: r.Weights[c.Name()], Strictness: s, Verdict: c.Compare(v, p, s)}
		f.Criteria = append(f.Criteria, cr)
		switch {
		case cr.Outcome == Skipped || s == Ignore:
			continue
		case cr.Outcome == Unknown:
			unknown = append(unknown, cr.Reason)
		case cr.Outcome == Mismatch && cr.Name == "remote_restriction":
			base, weak = cr.Weight, append(weak, cr.Reason)
		case cr.Outcome == Mismatch && (s == Must || cr.Bucket == candidate.Never):
			second = true
			if weakSource(cr.Source) {
				capAt, weak = min(capAt, CapWeak), append(weak, cr.Reason)
			} else {
				capAt, f.Broken, text = min(capAt, CapBroken), true, append(text, cr.Reason)
			}
		case cr.Outcome == Mismatch && cr.Name == "requirements" && reqCap == CapWeak && reqWhy == "":
			weak = append(weak, cr.Reason)
		case cr.Outcome == Mismatch:
			other = append(other, cr.Reason)
		}
		if cr.Weight > 0 {
			f.Of++
			if cr.Outcome == Unknown {
				num, den = num+cr.Weight*UnknownUtility*UnknownShare, den+cr.Weight*UnknownShare
			} else {
				f.ScoredOn++
				num, den = num+cr.Weight*cr.Utility, den+cr.Weight
			}
		}
	}
	if reqCap == CapUnmarked {
		unknown = append(unknown, "Required requirements are not checked yet")
	}
	for _, rs := range [][]string{text, weak, other, unknown} {
		for _, reason := range rs {
			if reason != "" {
				f.Reasons = append(f.Reasons, reason)
			}
		}
	}
	g := geoOf(v)
	g.held = p.Authorizations
	for _, t := range tiles {
		value, full := t.value(v, g)
		line, verdict, bucket := tileLine(f.Criteria, t.criterion, value != notStated)
		f.Tiles = append(f.Tiles, Tile{t.name, value, full, line, verdict, bucket})
	}
	f.Tiles = append(f.Tiles, keyFactTiles(v, p, f.Criteria)...)
	f.Tiles = slices.DeleteFunc(f.Tiles, func(t Tile) bool {
		return slices.Contains(r.OnlyWhenStated, t.Name) && slices.Contains([]string{"", notStated}, strings.TrimSpace(t.Value))
	})
	switch {
	case !v.Full:
		f.Broken = false
		f.State, f.Text = NoText, Texts[NoText]
	case noGoals(p.Goals):
		f.Broken = false
		f.State, f.Text = NoGoals, Texts[NoGoals]
	case f.ScoredOn == 0 && !f.Broken:
		f.State, f.Text = NoFacts, Texts[NoFacts]
	default:
		f.State = Scored
		if base >= 0 && second {
			capAt = min(capAt, CapBroken)
		}
		share := 1.0
		if den > base {
			share = num / (den - base)
		}
		if base >= 0 && !second {
			f.Score = min(capAt, int(math.Round(min(100*share, CapBroken+(CapWeak-CapBroken)*share))))
		} else if den > 0 {
			f.Score = min(capAt, int(math.Round(num/den*100)))
		}
		f.Bucket = Bucket(f.Score)
	}
	return f
}

func noGoals(g candidate.GoalsView) bool {
	return len(g.TargetRoles)+len(g.TimeZones) == 0 && g.EngagementType.IsZero() && g.WorkingTime.IsZero() && g.WorkMode.IsZero() && g.Locations.IsZero() && g.Domain.IsZero() &&
		(g.Compensation == nil || g.Compensation.CashMin == nil || *g.Compensation.CashMin <= 0)
}

var listCriteria = []string{"location", "work_mode", "engagement", "hours", "domain"}

func tileLine(cs []Criterion, name string, stated bool) (string, string, string) {
	free := neutral
	if stated && slices.Contains(listCriteria, name) {
		free = "✓"
	}
	for _, c := range cs {
		if c.Name != name {
			continue
		}
		switch {
		case c.Outcome == Match:
			return c.Reason, "✓", c.Bucket
		case c.Outcome == Mismatch && c.Name == "money" && c.Utility >= nearMinimum:
			return c.Reason, "≈", ""
		case c.Outcome == Mismatch:
			return c.Reason, "✕", c.Bucket
		case c.Outcome == Skipped && c.Reason != "":
			return c.Reason, free, ""
		case c.Outcome == Unknown && c.Reason != "":
			return c.Reason, "?", ""
		case c.Outcome == Unknown && stated:
			return "Cannot be compared with your goal", neutral, ""
		}
	}
	if stated {
		return "No preference stated", free, ""
	}
	return notStated, "?", ""
}

func Bucket(score int) string {
	switch {
	case score >= StrongFrom:
		return "Strong"
	case score >= PartialFrom:
		return "Partial"
	}
	return "Weak"
}

func weakSource(s facts.Source) bool {
	return s.Way == "" || s.Way == facts.Model || s.Way == facts.SiteField && s.Origin == facts.Aggregator
}

var (
	titleCutRe = regexp.MustCompile(`\s[-–—|]\s|[,(:@]|\[[^\]]*\]`)
	altRe      = regexp.MustCompile(`(?i)\s*/\s*|\s+(?:or|&)\s+`)
	roleStop   = wordSet(strings.Fields("of and the for in at to with a"))
)

func inSet(set map[string]bool, x string) bool { return set[x] || set[strings.TrimSuffix(x, "s")] }

func TitleAlternatives(title string) []string {
	parts := slices.DeleteFunc(titleCutRe.Split(title, -1), func(p string) bool { return strings.TrimSpace(p) == "" })
	if len(parts) == 0 {
		return nil
	}
	i := max(0, slices.IndexFunc(parts, func(p string) bool { return slices.ContainsFunc(Tokens(p), text.IsJobNoun) }))
	alts := altRe.Split(strings.TrimSpace(parts[i]), -1)
	for _, p := range parts[i+1:] {
		if t := Tokens(p); len(t) > 0 && text.IsJobNoun(t[len(t)-1]) {
			alts = append(alts, altRe.Split(strings.TrimSpace(p), -1)...)
		}
	}
	return alts
}

func role(targets []string, title string) float64 {
	best, tt, one := na, Tokens(title), map[string]bool{}
	for _, t := range targets {
		rt := Tokens(t)
		if len(rt) == 0 || len(tt) == 0 {
			continue
		}
		if len(rt) == 1 {
			one[rt[0]], best = true, max(best, 0)
			continue
		}
		common := 0
		for _, x := range rt {
			if has(tt, x) {
				common++
			}
		}
		best = max(best, 2*float64(common)/float64(len(rt)+len(tt)))
	}
	alts := TitleAlternatives(title)
	anyJob := slices.ContainsFunc(Tokens(strings.Join(alts, " ")), text.IsJobNoun)
	for _, alt := range alts {
		words := slices.DeleteFunc(Tokens(alt), func(x string) bool { return roleStop[x] })
		head, n := "", 0
		for _, x := range words {
			if text.IsJobNoun(x) || !anyJob {
				head = x
			}
			if inSet(one, x) {
				n++
			}
		}
		if inSet(one, head) {
			best = max(best, 0.5, float64(n)/float64(len(words)))
		}
	}
	return best
}

func Tokens(s string) []string {
	var out []string
	for _, t := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '+' && r != '#' && r != '.'
	}) {
		if t = strings.Trim(t, "."); t != "" && !has(out, t) {
			out = append(out, t)
		}
	}
	return out
}

func money(c *candidate.Compensation, m *Money, rates map[string]float64) float64 {
	if c == nil || c.CashMin == nil || *c.CashMin <= 0 || m == nil || m.Max <= 0 || m.Currency == "" ||
		(m.Tax == "net") != strings.EqualFold(c.GrossNet, "net") {
		return na
	}
	if hi := convert(m.Max, m, c.Currency, c.Period, rates); hi > 0 {
		return min(1, hi / *c.CashMin)
	}
	return na
}

func convert(x float64, m *Money, cur, period string, rates map[string]float64) float64 {
	if cur != "" && !strings.EqualFold(cur, m.Currency) {
		from, to := rates[m.Currency], rates[strings.ToUpper(cur)]
		if from <= 0 || to <= 0 {
			return 0
		}
		x = x * from / to
	}
	return x * perYear(m.Period) / perYear(period)
}

func perYear(period string) float64 {
	if n := map[string]float64{"month": 12, "day": 260, "hour": 2080}[period]; n > 0 {
		return n
	}
	return 1
}

func restriction(auths []candidate.WorkAuthorization, ps []places.Place, open, known bool) (float64, bool) {
	switch {
	case open:
		return 1, false
	case !known:
		return na, false
	}
	var restricted []string
	for _, pl := range ps {
		restricted = append(restricted, pl.Countries...)
	}
	out := na
	if len(auths) > 0 && len(restricted) > 0 {
		out = 0
	}
	var have []places.Authorization
	for _, a := range auths {
		have = append(have, places.Authorization{Country: a.Country, Eligible: a.Status == "eligible"})
	}
	eligible, listed := places.Authorized(have, restricted)
	if eligible {
		return 1, true
	}
	return out, listed
}

func overlap(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return na
	}
	for _, x := range a {
		if has(b, x) {
			return 1
		}
	}
	return 0
}

func has(xs []string, x string) bool {
	for _, y := range xs {
		if strings.EqualFold(strings.TrimSpace(y), strings.TrimSpace(x)) {
			return true
		}
	}
	return false
}

func symbol(currency string) string {
	for _, c := range config.Currencies {
		if c.Symbol != "" && strings.EqualFold(c.Code, currency) {
			return c.Symbol
		}
	}
	if currency == "" {
		return ""
	}
	return currency + " "
}

func cash(low, high float64) string {
	lo, loUnit := compact(low)
	hi, hiUnit := compact(high)
	switch {
	case lo == "":
		return hi + hiUnit
	case hi == "":
		return lo + loUnit
	case loUnit == hiUnit:
		return lo + "–" + hi + hiUnit
	}
	return lo + loUnit + "–" + hi + hiUnit
}

func compact(x float64) (string, string) {
	if math.Round(x) < 1000 {
		return amount(x), ""
	}
	if v := tenths(x / 1e3); v < 1000 {
		return strconv.FormatFloat(v, 'f', -1, 64), "k"
	}
	return strconv.FormatFloat(tenths(x/1e6), 'f', -1, 64), "M"
}

func tenths(x float64) float64 {
	return math.Round(x*10) / 10
}

func list(xs []string, empty string) string {
	var out []string
	for _, x := range xs {
		if x = strings.TrimSpace(strings.ReplaceAll(x, "_", "-")); x != "" {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return empty
	}
	return strings.Join(out, " · ")
}

func per(period string) string {
	if period == "" {
		return ""
	}
	if period == "hour" {
		return " an " + period
	}
	return " a " + period
}

func amount(x float64) string {
	if x <= 0 {
		return ""
	}
	s := strconv.FormatInt(int64(math.Round(x)), 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
