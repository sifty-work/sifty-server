package fit

import (
	_ "embed"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/skills"
)

//go:embed common-words.txt
var commonWordsBytes []byte

var (
	commonWords = wordSet(strings.Fields(string(commonWordsBytes)))
	wordRe      = regexp.MustCompile(`[a-z][a-z0-9+#.\-/]*[a-z0-9+#]|[a-z]`)
	leadKeyRe   = regexp.MustCompile(`(?i)\b(lead|leading|manage|managing|management|head|director|vp|cto|ceo|coo|president)\b`)
	engKeyRe    = regexp.MustCompile(`(?i)\b(engineer|engineering|developer|architect|programmer|technical|backend|frontend|software)\b`)
)

func names[T, R any](xs []T, name func(T) R) []R {
	out := make([]R, len(xs))
	for i, x := range xs {
		out[i] = name(x)
	}
	return out
}

func normalizeKey(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(strings.TrimSpace(s)), " "))
	return strings.Trim(s, ".,;:!?–—-'\"()")
}

func decide(text string, confirmed []candidate.ConfirmedFact, dy candidate.DerivedYears) (verdict, evidence string) {
	key := normalizeKey(text)
	for _, c := range confirmed {
		if normalizeKey(c.Text) == key {
			if c.Have {
				return "✓", "Confirmed by you"
			}
			return "✕", "Confirmed by you"
		}
	}
	if _, ok := skills.YearsIn(text); ok {
		return "?", yearsEvidence(text, dy)
	}
	return "?", ""
}

func readRequirements(p ProfileView, v Vacancy) ([]SkillEntry, []RequirementLine) {
	if !v.Analysed {
		return nil, nil
	}
	lines := make([]skills.Line, len(v.Requirements))
	for i, r := range v.Requirements {
		lines[i] = skills.Line{Text: r.Text, Required: r.Level == "required"}
	}
	entries, rest := skills.Entries(lines)
	idx := skills.NewIndex(
		names(p.Skills, func(s candidate.Skill) skills.Held { return skills.Held{Name: s.Name, Level: s.Level} }),
		names(p.AbsentSkills, func(s candidate.AbsentSkill) string { return s.Name })).WithAssumed(p.Assumed)
	var entriesOut []SkillEntry
	for _, e := range entries {
		out := SkillEntry{Demand: e.Demand, Lines: e.Lines, NiceToHave: e.NiceToHave, Verdict: idx.Verdict(e), Required: e.Required, Index: e.Index, Chips: []Chip{}}
		out.Counts = out.Verdict
		if out.Verdict == "?" && !slices.ContainsFunc(e.Names, func(n string) bool { return idx.Have(n) != "" && idx.Have(n) != skills.No }) {
			out.Counts = "✕"
		}
		for _, name := range e.Names {
			have := idx.Have(name)
			listed := have == skills.Listed
			if listed {
				have = ""
			}
			a, assumed := idx.Assumed(name)
			out.Skills = append(out.Skills, SkillHave{Name: name, Have: have, Assumed: assumed, From: a.From, Listed: listed})
		}
		entriesOut = append(entriesOut, out)
	}
	var rows []RequirementLine
	for _, i := range rest {
		req := v.Requirements[i]
		verdict, evidence := decide(req.Text, p.Confirmed, p.DerivedYears)
		rows = append(rows, RequirementLine{Index: i, Text: req.Text, Level: req.Level, Verdict: verdict, Evidence: evidence})
	}
	return entriesOut, rows
}

func yearsEvidence(text string, dy candidate.DerivedYears) string {
	years := dy.Total
	if leadKeyRe.MatchString(text) {
		years = dy.Leading
	} else if engKeyRe.MatchString(text) {
		years = dy.Engineering
	}
	switch {
	case years <= 0:
		return ""
	case years == 1:
		return "1 year"
	}
	return fmt.Sprintf("%d years", years)
}

func IsLevel(level string) bool {
	return level == skills.No || slices.Contains(skills.Levels(), level)
}

func ConfirmRow(text string, have bool, me candidate.MeData) (candidate.MeData, bool) {
	if slices.ContainsFunc(me.ConfirmedFacts, func(f candidate.ConfirmedFact) bool { return f.Text == text }) {
		return me, false
	}
	me.ConfirmedFacts = append(me.ConfirmedFacts, candidate.ConfirmedFact{Text: text, Have: have})
	return me, true
}

func SetLevel(skill, level string, me candidate.MeData) (candidate.MeData, bool) {
	sameSkill := func(name string) bool {
		return strings.EqualFold(name, skill) || slices.ContainsFunc(skills.Groups(name), func(g string) bool { return strings.EqualFold(g, skill) })
	}
	if level == skills.No {
		held := len(me.Skills)
		me.Skills = slices.DeleteFunc(me.Skills, func(s candidate.Skill) bool { return sameSkill(s.Name) })
		changed := len(me.Skills) != held
		if !slices.ContainsFunc(me.AbsentSkills, func(a candidate.AbsentSkill) bool { return sameSkill(a.Name) }) {
			me.AbsentSkills = append(me.AbsentSkills, candidate.AbsentSkill{Name: skill})
			changed = true
		}
		return me, changed
	}
	absent := len(me.AbsentSkills)
	me.AbsentSkills = slices.DeleteFunc(me.AbsentSkills, func(a candidate.AbsentSkill) bool { return sameSkill(a.Name) })
	changed := len(me.AbsentSkills) != absent
	held := false
	for i, s := range me.Skills {
		if !sameSkill(s.Name) {
			continue
		}
		held = true
		if s.Level != level {
			me.Skills[i].Level, changed = level, true
		}
	}
	if !held {
		me.Skills = append(me.Skills, candidate.Skill{Name: skill, Level: level})
		changed = true
	}
	return me, changed
}

func wordSet(ws []string) map[string]bool {
	out := map[string]bool{}
	for _, w := range ws {
		out[w] = true
	}
	return out
}

func stem(w string) string {
	for _, suf := range []string{"ations", "ation", "ings", "ing", "ions", "ion", "ers", "er", "ies", "es", "ed", "s", "al", "ly"} {
		if len(w) > len(suf)+3 && strings.HasSuffix(w, suf) {
			return strings.TrimSuffix(w, suf)
		}
	}
	return w
}

func wordParts(w string) []string {
	return strings.FieldsFunc(w, func(r rune) bool { return r == '.' || r == '/' || r == '-' })
}

func allIn(set map[string]bool, w string, norm func(string) string) bool {
	ps := wordParts(w)
	return set[norm(w)] || len(ps) > 1 && !slices.ContainsFunc(ps, func(p string) bool { return !set[norm(p)] })
}

func Known(me candidate.MeData) map[string]bool {
	texts := names(me.Skills, func(s candidate.Skill) string { return s.Name })
	for _, e := range me.Experience {
		texts = append(texts, e.Title, e.Summary, strings.Join(e.Skills, " "))
	}
	for _, c := range me.ConfirmedFacts {
		if c.Have {
			texts = append(texts, c.Text, c.Statement)
		}
	}
	var ws []string
	for _, w := range wordRe.FindAllString(strings.ToLower(strings.Join(texts, " ")), -1) {
		ws = append(append(ws, stem(w)), names(wordParts(w), stem)...)
	}
	return wordSet(ws)
}

func familiar(text, verdict string, known map[string]bool) string {
	if verdict != "?" {
		return verdict
	}
	if _, years := skills.YearsIn(text); years {
		return ""
	}
	out := ""
	for _, w := range wordRe.FindAllString(strings.ToLower(text), -1) {
		switch {
		case len(w) < 2 || allIn(commonWords, w, strings.ToLower):
		case allIn(known, w, stem):
			return "✓"
		default:
			out = "✕"
		}
	}
	return out
}
