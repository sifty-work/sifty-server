package answer

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strings"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/text"
)

const (
	noteNotInMyData   = "Not in My data"
	noteConsent       = "Your consent"
	noteHowHeard      = "Left to you"
	noteFile          = "Attach this file to the form yourself"
	noteCV            = "Attach your CV to the form yourself"
	noteNoAnswerYet   = "Sifty has no answer for this yet"
	anotherCompany    = "[another company]"
	noteAnswerInForm  = "Answer this one in the form yourself"
	noteExtensionFill = "Filled by the Sifty extension from your application form answers"

	noteSomeCountries    = "Left to you: you can work in some of this job's countries, not all"
	noteNoCountry        = "Left to you: this job names no country"
	noteNoOptionCountry  = "Left to you: none of the options is this job's country"
	noteRelocationUnset  = "Left to you: relocation is not set in your profile"
	noteRelocationPlaces = "Left to you: your relocation places do not include this job's country"
	noteNoRemote         = "Left to you: no remote preference in your profile"
	noteNoHybrid         = "Left to you: no hybrid preference in your profile"
	noteProfilesDiffer   = "Left to you: your profiles differ on this"
	noteNoProfile        = "Left to you: no profile holds this job"
	noteNotYesNo         = "Left to you: the options are not a yes or no"
	noteNoEarlierApplied = "Left to you: no earlier application to this company in Sifty"
)

const (
	kindAuthorization = "authorization"
	kindFollowOn      = "follow_on"
	kindCountries     = "countries"
	kindRelocation    = "relocation"
	kindRemote        = "remote"
	kindHybrid        = "hybrid"
	kindEmployer      = "employer"
	kindApplied       = "applied"
)

var extensionAnswerKeys = map[string]bool{
	"gender": true, "race": true, "ethnicity": true, "disability": true, "veteran": true,
}

type Coded struct {
	Data Data
	Rest Rest
}

type setting struct {
	v      Vacancy
	facts  VacancyFacts
	chosen *Answer
}

func (c Coded) Answer(ctx context.Context, v Vacancy, f formread.Form, have Answers) (Answers, error) {
	known, err := c.Data.Known(ctx)
	if err != nil {
		return nil, err
	}
	st := setting{v: v}
	if v.ID > 0 {
		if st.facts, err = c.Data.Vacancy(ctx, v.ID); err != nil {
			return nil, err
		}
	}
	picked := savedQA(known, v.Company)
	out := Answers{}
	var left []formread.Field
	answerOne := func(fl formread.Field) {
		if h, ok := have[fl.ID]; ok && h.Source == formread.SourceUser {
			out[fl.ID] = h
			return
		}
		a, toRest, _ := answerField(fl, known, picked, st)
		if h, ok := have[fl.ID]; toRest && ok && len(h.Values) > 0 && (h.Source == formread.SourceDrafted || h.Source == SourceMyData) {
			a, toRest = h, false
		}
		out[fl.ID] = a
		if toRest {
			left = append(left, fl)
		}
	}
	for _, fl := range f.Fields {
		if kindOf(fl) != kindFollowOn {
			answerOne(fl)
		}
	}
	for _, fl := range f.Fields {
		if kindOf(fl) == kindCountries {
			chosen := out[fl.ID]
			st.chosen = &chosen
			break
		}
	}
	for _, fl := range f.Fields {
		if kindOf(fl) == kindFollowOn {
			answerOne(fl)
		}
	}
	if c.Rest == nil || len(left) == 0 {
		return out, nil
	}
	got, err := c.Rest.Complete(ctx, v, known, formread.Form{URL: f.URL, System: f.System, Fields: left}, out)
	if err != nil {
		return out, err
	}
	for _, fl := range left {
		if a, ok := got[fl.ID]; ok {
			out[fl.ID] = a
		}
	}
	return out, nil
}

func fromMyData(fl formread.Field, key string, vals []Value, note string) Answer {
	basis := formread.Basis{Sources: []string{"My data · " + strings.ReplaceAll(key, "_", " ")}}
	if !isChoice(fl.Kind, fl.Options) {
		return Answer{Values: []string{joinTexts(vals)}, Source: SourceMyData, Note: note, Basis: basis}
	}
	if picked, ok := pick(fl.Kind, fl.Options, vals); ok {
		return Answer{Values: picked, Source: SourceMyData, Note: note, Basis: basis}
	}
	return Answer{Note: "Profile says " + joinTexts(vals) + "; none of the options match"}
}

func saved(k Known, keep func(QA) bool) (map[string]QA, []QA) {
	byKey := map[string]QA{}
	var ordered []QA
	for _, q := range k.QA {
		if n := text.Key(q.Question); byKey[n].Answer == "" && strings.TrimSpace(q.Answer) != "" && keep(q) {
			byKey[n], ordered = q, append(ordered, q)
		}
	}
	return byKey, ordered
}

func savedQA(known Known, company string) map[string]QA {
	m, _ := saved(known, func(q QA) bool { return text.Key(q.Question) != "" && !aboutOtherCompany(q, company) })
	return m
}

func companyName(company string) string {
	return strings.Join(text.CompanyWords(company), " ")
}

func aboutOtherCompany(q QA, company string) bool {
	own := companyName(q.Company)
	return own != "" && own != companyName(company) && len(text.Spans(q.Answer, own)) > 0
}

var legalTail = regexp.MustCompile(`^[^\p{L}\p{N}]+([\p{L}\p{N}]+)`)

func nameSpans(s, company string) [][2]int {
	spans := text.Spans(s, companyName(company))
	for i := range spans {
		for {
			m := legalTail.FindStringSubmatchIndex(s[spans[i][1]:])
			if m == nil || !text.IsLegalSuffix(text.Key(s[spans[i][1]+m[2]:spans[i][1]+m[3]])) {
				break
			}
			spans[i][1] += m[3]
		}
	}
	return spans
}

func maskCompany(s, written, company string) string {
	if companyName(written) == "" || companyName(written) == companyName(company) {
		return s
	}
	var sb strings.Builder
	last := 0
	for _, sp := range nameSpans(s, written) {
		sb.WriteString(s[last:sp[0]] + anotherCompany)
		last = sp[1]
	}
	sb.WriteString(s[last:])
	return sb.String()
}

func extOptionCodes(key string, options []string, known Known) []string {
	codes := make([]string, len(options))
	vals := known.ExtensionValues[key]
	for i, opt := range options {
		optKey := text.Key(opt)
	next:
		for _, v := range vals {
			matched := text.Key(v.Text) == optKey
			if !matched {
				for _, m := range v.Match {
					if text.Key(m) == optKey {
						matched = true
						break
					}
				}
			}
			if matched && len(v.Match) > 0 {
				codes[i] = v.Match[0]
				break next
			}
		}
	}
	return codes
}

func Listed(fl formread.Field, known Known, company string) bool {
	if fl.Source == string(SourceMyData) || fl.Source == string(SourceQA) || fl.Source == formread.SourceUser {
		return true
	}
	_, _, open := answerField(fl, known, savedQA(known, company), setting{})
	return open
}

func leftOpen(key string) bool { return key == "" || vocab.drafted[key] }

type standard struct{ kind, company string }

func kindOf(fl formread.Field) string {
	return standardOf(fl, KeyOf(fl.Label, fl.Kind, fl.Options)).kind
}

func standardOf(fl formread.Field, key string) standard {
	padded := " " + text.Key(text.SplitCamelCase(fl.Label)) + " "
	if key == "work_authorization" || key == "sponsorship" {
		if containsAny(padded, vocab.followOn) {
			return standard{kind: kindFollowOn}
		}
		return standard{kind: kindAuthorization}
	}
	plain := slices.Contains([]string{formread.KindYesNo, formread.KindChoice, formread.KindShortText}, fl.Kind)
	var found []standard
	add := func(kind string, ok bool) {
		if ok {
			found = append(found, standard{kind: kind})
		}
	}
	add(kindCountries, (fl.Kind == formread.KindChoice || fl.Kind == formread.KindMultipleChoice) && containsAny(padded, vocab.contains["expected_countries"]))
	add(kindRelocation, plain && containsAny(padded, vocab.contains["relocation"]))
	add(kindRemote, plain && containsAny(padded, vocab.contains["remote"]))
	add(kindHybrid, plain && containsAny(padded, vocab.contains["hybrid"]))
	add(kindApplied, plain && containsAny(padded, vocab.contains["applied_before"]))
	if company, ok := employerOf(fl.Label); ok && plain {
		found = append(found, standard{kindEmployer, company})
	}
	if len(found) != 1 {
		return standard{}
	}
	return found[0]
}

func employerOf(label string) (string, bool) {
	m := vocab.employer.FindStringSubmatch(label)
	if m == nil {
		return "", false
	}
	rest := m[1]
	if i := strings.IndexAny(rest, "?,;:!"); i >= 0 {
		rest = rest[:i]
	}
	words := strings.Fields(rest)
	if n := len(words); n > 0 && strings.EqualFold(words[n-1], "before") {
		words = words[:n-1]
	}
	rest = strings.Join(words, " ")
	switch {
	case rest == "" || vocab.companyWord[text.Key(rest)]:
		return "", true
	case ProperName(rest):
		return rest, true
	}
	return "", false
}

func placeCondition(label string, known Known) []string {
	m := vocab.condition.FindStringSubmatch(label)
	if m == nil || known.Countries == nil {
		return nil
	}
	return known.Countries(m[1])
}

func conditionNote(condition []string, known Known) string {
	where := ""
	if vals := known.Values["country"]; len(vals) > 0 {
		where = vals[0].Text
	}
	here := known.Countries(where)
	switch {
	case len(here) == 0:
		return noteNotInMyData
	case slices.ContainsFunc(here, func(c string) bool { return slices.Contains(condition, c) }):
		return ""
	}
	return "Does not apply: you are located in " + where + ". Type N/A if the form requires an answer."
}

func fromSaved(fl formread.Field, saved map[string]QA) (Answer, bool) {
	q, ok := saved[text.Key(fl.Label)]
	if !ok {
		return Answer{}, false
	}
	val := Value{Text: strings.TrimSpace(q.Answer)}
	basis := formread.Basis{Sources: []string{"Questions & Answers · " + q.Question}}
	if !isChoice(fl.Kind, fl.Options) {
		return Answer{Values: []string{val.Text}, Source: SourceQA, Basis: basis}, true
	}
	if picked, ok := pick(fl.Kind, fl.Options, []Value{val}); ok {
		return Answer{Values: picked, Source: SourceQA, Basis: basis}, true
	}
	return Answer{}, false
}

func answerField(fl formread.Field, known Known, saved map[string]QA, st setting) (a Answer, toRest, open bool) {
	key := KeyOf(fl.Label, fl.Kind, fl.Options)
	switch {
	case extensionAnswerKeys[key]:
		return Answer{ExtensionKey: key, ExtensionOptions: extOptionCodes(key, fl.Options, known), Note: noteExtensionFill}, false, false
	case vocab.sensitive[key]:
		return Answer{Note: noteAnswerInForm}, false, false
	case key == "resume":
		return Answer{Note: noteCV}, false, false
	case fl.Kind == formread.KindFile:
		return Answer{Note: noteFile}, false, false
	case key == "consent":
		return Answer{Note: noteConsent}, false, false
	case key == "how_heard":
		return Answer{Note: noteHowHeard}, false, false
	}
	std := standardOf(fl, key)
	condition := placeCondition(fl.Label, known)
	if std.kind != "" || len(condition) > 0 {
		if a, ok := fromSaved(fl, saved); ok {
			return a, false, false
		}
	}
	if len(condition) > 0 {
		if note := conditionNote(condition, known); note != "" {
			return Answer{Note: note}, false, false
		}
	}
	if std.kind != "" {
		return standardAnswer(fl, key, std, known, st), false, false
	}
	if vals := known.Values[key]; len(vals) > 0 {
		return fromMyData(fl, key, vals, ""), false, false
	}
	if a, ok := fromSaved(fl, saved); ok {
		return a, false, leftOpen(key)
	}
	if leftOpen(key) {
		return Answer{Note: noteNoAnswerYet}, true, true
	}
	return Answer{Note: noteNotInMyData}, false, false
}

func leftToUser(note string) Answer { return Answer{Note: note} }

func yesNo(fl formread.Field, key string, yes bool) Answer {
	return fromMyData(fl, key, []Value{{Text: map[bool]string{true: "Yes", false: "No"}[yes]}}, "")
}

func plainYesNo(fl formread.Field) bool {
	if fl.Kind != formread.KindChoice && len(fl.Options) == 0 {
		return true
	}
	if len(fl.Options) != 2 {
		return false
	}
	a, b := text.Key(fl.Options[0]), text.Key(fl.Options[1])
	return a == "yes" && b == "no" || a == "no" && b == "yes"
}

func agreed(holders []Holder, stance func(Holder) Stance) (Stance, string) {
	if len(holders) == 0 {
		return StanceNone, noteNoProfile
	}
	first := stance(holders[0])
	for _, h := range holders[1:] {
		if stance(h) != first {
			return StanceNone, noteProfilesDiffer
		}
	}
	return first, ""
}

func standardAnswer(fl formread.Field, key string, std standard, known Known, st setting) Answer {
	switch std.kind {
	case kindFollowOn:
		return followOnAnswer(fl, key, known, st)
	case kindAuthorization:
		return authorizationAnswer(fl, key, known, st)
	case kindCountries:
		return countriesAnswer(fl, known, st)
	case kindRelocation, kindRemote, kindHybrid:
		return profileAnswer(fl, std.kind, st)
	case kindEmployer:
		return employerAnswer(fl, std, known, st)
	}
	if st.facts.AppliedBefore {
		return yesNo(fl, "applied_before", true)
	}
	return leftToUser(noteNoEarlierApplied)
}

func authorizationAnswer(fl formread.Field, key string, known Known, st setting) Answer {
	if known.Covered == nil {
		return leftToUser(noteNotInMyData)
	}
	if _, _, stated := known.Covered(nil); !stated {
		return leftToUser(noteNotInMyData)
	}
	codes := known.Countries(fl.Label)
	switch {
	case len(codes) > 0:
	case AsksResidence(fl.Label):
		where := ""
		if vals := known.Values["country"]; len(vals) > 0 {
			where = vals[0].Text
		}
		if codes = known.Countries(where); len(codes) == 0 {
			return leftToUser(noteNotInMyData)
		}
	default:
		if codes = st.facts.Countries; len(codes) == 0 {
			return leftToUser(noteNoCountry)
		}
	}
	all, any, _ := known.Covered(codes)
	if all || !any {
		return yesNo(fl, key, all == (key == "work_authorization"))
	}
	return leftToUser(noteSomeCountries)
}

func followOnAnswer(fl formread.Field, key string, known Known, st setting) Answer {
	if st.chosen == nil {
		return authorizationAnswer(fl, key, known, st)
	}
	if len(st.chosen.Values) == 0 {
		return leftToUser(cmp.Or(st.chosen.Note, noteNoCountry))
	}
	if known.Covered == nil {
		return leftToUser(noteNotInMyData)
	}
	if _, _, stated := known.Covered(nil); !stated {
		return leftToUser(noteNotInMyData)
	}
	var codes []string
	for _, v := range st.chosen.Values {
		codes = append(codes, known.Countries(v)...)
	}
	all, _, _ := known.Covered(codes)
	return yesNo(fl, key, all == (key == "work_authorization"))
}

func countriesAnswer(fl formread.Field, known Known, st setting) Answer {
	if len(st.facts.Countries) == 0 || known.Countries == nil {
		return leftToUser(noteNoCountry)
	}
	var picked []string
	for _, o := range fl.Options {
		if slices.ContainsFunc(known.Countries(o), func(c string) bool { return slices.Contains(st.facts.Countries, c) }) {
			picked = append(picked, o)
		}
	}
	if len(picked) == 0 {
		return leftToUser(noteNoOptionCountry)
	}
	if fl.Kind != formread.KindMultipleChoice {
		picked = picked[:1]
	}
	return Answer{Values: picked, Source: SourceMyData, Basis: formread.Basis{Sources: []string{"Vacancy · places"}}}
}

func profileAnswer(fl formread.Field, kind string, st setting) Answer {
	stance, unset := func(h Holder) Stance { return h.Relocation }, noteRelocationUnset
	switch kind {
	case kindRemote:
		stance, unset = func(h Holder) Stance { return h.Remote }, noteNoRemote
	case kindHybrid:
		stance, unset = func(h Holder) Stance { return h.Hybrid }, noteNoHybrid
	}
	got, note := agreed(st.facts.Holders, stance)
	switch {
	case note != "":
		return leftToUser(note)
	case got == StanceOutside:
		return leftToUser(noteRelocationPlaces)
	case got == StanceNone:
		return leftToUser(unset)
	case !plainYesNo(fl):
		return leftToUser(noteNotYesNo)
	}
	return yesNo(fl, kind, got == StanceYes)
}

func employerAnswer(fl formread.Field, std standard, known Known, st setting) Answer {
	company := cmp.Or(std.company, st.v.Company)
	switch {
	case companyName(company) == "":
		return leftToUser(noteNoProfile)
	case len(known.Employers) == 0:
		return leftToUser(noteNotInMyData)
	}
	return yesNo(fl, "former_employer", slices.ContainsFunc(known.Employers, func(e string) bool { return companyName(e) == companyName(company) }))
}
