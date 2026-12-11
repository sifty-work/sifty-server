package candidate

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sifty-works/sifty-server/internal/places"
)

type Stance int

const (
	StanceNone Stance = iota
	StanceYes
	StanceNo
	StanceOutside
)

type Choice struct {
	Label string
	Match []string
}

type Names struct {
	Full, First, Last, Preferred string
}

var choiceSynonyms = map[string][]string{"man": {"male"}, "woman": {"female"}}

func (me MeData) Names() Names {
	var n Names
	if legal := strings.Fields(orElse(me.LegalName, me.DisplayName)); len(legal) > 0 {
		n.Full, n.First, n.Last = strings.Join(legal, " "), legal[0], strings.Join(legal[1:], " ")
	}
	if shown := strings.Fields(orElse(me.DisplayName, me.LegalName)); len(shown) > 0 {
		n.Preferred = shown[0]
	}
	return n
}

func (me MeData) LatestJob() *Experience {
	var latest *Experience
	for i := range me.Experience {
		e := &me.Experience[i]
		if e.Current {
			return e
		}
		if latest == nil || e.Start > latest.Start {
			latest = e
		}
	}
	return latest
}

func (a Availability) NoticeText() string {
	n := a.NoticeValue
	if n == nil || a.NoticeUnit == "" {
		return ""
	}
	switch {
	case *n == 0:
		return "Immediately"
	case *n == 1:
		return "1 " + a.NoticeUnit
	}
	return fmt.Sprintf("%d %ss", *n, a.NoticeUnit)
}

func (c Compensation) SalaryText() string {
	if c.CashTarget == nil {
		return ""
	}
	per := ""
	if c.Period != "" {
		per = "per " + c.Period
	}
	return joinFilled(" ", strconv.FormatFloat(*c.CashTarget, 'f', -1, 64), c.Currency, per)
}

func (l Location) Text() string { return joinFilled(", ", l.City, l.Country) }

func (b Buckets) ModeStance(mode string) Stance {
	switch b.Of(mode) {
	case Preferred, Possible:
		return StanceYes
	case Unwanted, Never:
		return StanceNo
	}
	return StanceNone
}

func (p ProfileData) RelocationStance(countries []string) Stance {
	switch p.Relocation {
	case "yes":
		return StanceYes
	case "no":
		return StanceNo
	case "places":
		if places.RelocatesTo(p.RelocationPlaces, countries) {
			return StanceYes
		}
		return StanceOutside
	}
	return StanceNone
}

func (me MeData) HeldAuthorizations() []places.Authorization {
	have := []places.Authorization{}
	for _, a := range me.WorkAuthorizations {
		if a.Status == "eligible" || a.Status == "need_visa" {
			have = append(have, places.Authorization{Country: a.Country, Eligible: a.Status == "eligible"})
		}
	}
	return have
}

func ExtensionChoices() map[string][]Choice {
	o := Options()
	out := map[string][]Choice{}
	for key, items := range map[string][]OptionItem{
		"gender":     o.Gender,
		"race":       o.Race,
		"ethnicity":  o.Ethnicity,
		"disability": o.Disability,
		"veteran":    o.VeteranStatus,
	} {
		choices := make([]Choice, len(items))
		for i, item := range items {
			choices[i] = Choice{Label: item.Label, Match: append([]string{item.Value}, choiceSynonyms[item.Value]...)}
		}
		out[key] = choices
	}
	return out
}

func joinFilled(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}

func orElse(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
