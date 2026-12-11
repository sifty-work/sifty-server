package fit

import (
	"slices"

	"github.com/sifty-works/sifty-server/internal/skills"
)

const CoveredVerdict = "covered"

var verdictRank = map[string]int{"✕": 0, "?": 1, "≈": 2, "✓": 3}

func rankOf(verdict string) int {
	if r, ok := verdictRank[verdict]; ok {
		return r
	}
	return verdictRank["?"]
}

func held(s SkillHave) bool {
	return s.Listed || s.Have != "" && s.Have != skills.No
}

func alternativeTo(e SkillEntry, name string) (SkillHave, bool) {
	i := slices.IndexFunc(e.Skills, func(s SkillHave) bool { return s.Name != name && held(s) })
	if i < 0 {
		return SkillHave{}, false
	}
	return e.Skills[i], true
}

func chipFor(e SkillEntry, s SkillHave) Chip {
	switch {
	case s.Have == skills.No:
		return Chip{Name: s.Name, Verdict: "✕"}
	case held(s):
		if _, ok := verdictRank[e.Verdict]; ok {
			return Chip{Name: s.Name, Verdict: e.Verdict}
		}
	default:
		if other, ok := alternativeTo(e, s.Name); ok && e.Verdict == "✓" {
			return Chip{Name: s.Name, Verdict: CoveredVerdict, Covered: "Covered by " + other.Name + " in your profile"}
		}
	}
	return Chip{Name: s.Name, Verdict: "?"}
}

func (f Fit) BandSkills() []SkillEntry {
	var out []SkillEntry
	for _, required := range []bool{true, false} {
		column := slices.DeleteFunc(slices.Clone(f.Skills), func(e SkillEntry) bool { return e.Required != required })
		slices.SortStableFunc(column, func(a, b SkillEntry) int { return rankOf(a.Verdict) - rankOf(b.Verdict) })
		out = append(out, column...)
	}
	shown := map[string]bool{}
	for i := range out {
		out[i].Chips = []Chip{}
		for _, s := range out[i].Skills {
			if shown[s.Name] {
				continue
			}
			shown[s.Name] = true
			out[i].Chips = append(out[i].Chips, chipFor(out[i], s))
		}
	}
	return out
}
