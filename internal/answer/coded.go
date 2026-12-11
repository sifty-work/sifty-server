package answer

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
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
	noteCustomControl = "Fill this on the form; Sifty cannot read this control."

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
	noteNotACountry      = "Left to you: a chosen location is not a country"
	noteNoLocation       = "Left to you: no location is chosen"
	noteUnclear          = "Left to you: unclear whether this asks about work authorization or sponsorship"
)

const noteLeftPrefix = "Left to you"

func leftNote(note string) bool {
	return note == noteNotInMyData || strings.HasPrefix(note, noteLeftPrefix+": ") || strings.HasPrefix(note, "Does not apply: ")
}

const (
	kindAuthorization = "authorization"
	kindUnclear       = "unclear"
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
	v       Vacancy
	facts   VacancyFacts
	chosen  *Answer
	listing bool
}

func kept(h Answer) bool {
	if len(h.Values) > 0 {
		return h.Source == formread.SourceUser || h.Source == formread.SourceDrafted || h.Source == SourceMyData
	}
	return h.Source == formread.SourceUser || (h.Note != "" && h.Note != noteNoAnswerYet)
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
	answerOne := func(fl formread.Field) error {
		if h, ok := have[fl.ID]; ok && h.Source == formread.SourceUser {
			out[fl.ID] = h
			return nil
		}
		a, toRest, _, err := answerField(fl, known, picked, st)
		if err != nil {
			return err
		}
		if h, ok := have[fl.ID]; toRest && ok && kept(h) {
			a, toRest = h, false
		}
		out[fl.ID] = a
		if toRest {
			left = append(left, fl)
		}
		return nil
	}
	for pass := 0; pass < 2; pass++ {
		if pass == 1 {
			for _, fl := range f.Fields {
				if kindOf(fl) == kindCountries {
					chosen := out[fl.ID]
					st.chosen = &chosen
					break
				}
			}
		}
		for _, fl := range f.Fields {
			if followOn := kindOf(fl) == kindFollowOn; followOn == (pass == 1) {
				if err := answerOne(fl); err != nil {
					return nil, err
				}
			}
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

func Listed(fl formread.Field, known Known, company string, idle bool) (formread.Field, bool) {
	if fl.Source == string(SourceMyData) || fl.Source == string(SourceQA) || fl.Source == formread.SourceUser {
		return fl, true
	}
	fresh, _, open, _ := answerField(fl, known, savedQA(known, company), setting{listing: true})
	switch {
	case len(fl.Values) == 0 && leftNote(fl.Note) && len(fresh.Values) > 0:
		fl.Values, fl.Source, fl.Note, fl.Basis = fresh.Values, string(fresh.Source), fresh.Note, fresh.Basis
		return fl, true
	case len(fl.Values) == 0 && leftNote(fl.Note):
		return fl, true
	case open && idle && len(fl.Values) == 0 && fl.Note == "" && fl.Source == "":
		fl.Note = noteNoAnswerYet
	}
	return fl, open
}

func Rows(ctx context.Context, data Data, v Vacancy, fields []formread.Field, known Known, idle bool) ([]formread.Field, error) {
	rows := make([]formread.Field, 0, len(fields))
	var got Answers
	for _, fl := range fields {
		row, ok := Listed(fl, known, v.Company, idle)
		if !ok && len(fl.Values) == 0 && fl.Note == "" && fl.Source == "" {
			if got == nil {
				var err error
				if got, err = (Coded{Data: data}).Answer(ctx, v, formread.Form{Fields: fields}, nil); err != nil {
					return nil, err
				}
			}
			a := got[fl.ID]
			row.Values, row.Source, row.Note, row.Basis = append([]string{}, a.Values...), string(a.Source), a.Note, a.Basis
			ok = len(a.Values) > 0 || leftNote(a.Note)
		}
		if ok {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func leftOpen(key string) bool { return key == "" || vocab.drafted[key] }

type standard struct{ kind, company string }

func kindOf(fl formread.Field) string {
	return standardOf(fl, KeyOf(fl.Label, fl.Kind, fl.Options)).kind
}

func standardOf(fl formread.Field, key string) standard {
	padded := " " + text.Key(text.SplitCamelCase(fl.Label)) + " "
	if key == "authorization_unclear" {
		return standard{kind: kindUnclear}
	}
	if key == "work_authorization" || key == "sponsorship" {
		if containsAny(padded, vocab.contains["follow_on"]) {
			return standard{kind: kindFollowOn}
		}
		return standard{kind: kindAuthorization}
	}
	var found []standard
	add := func(kind string, ok bool) {
		if ok {
			found = append(found, standard{kind: kind})
		}
	}
	add(kindCountries, (fl.Kind == formread.KindChoice || fl.Kind == formread.KindMultipleChoice) && containsAny(padded, vocab.contains["expected_countries"]))
	add(kindRelocation, takesYesNo(fl, true) && containsAny(padded, vocab.contains["relocation"]))
	add(kindRemote, takesYesNo(fl, true) && containsAny(padded, vocab.contains["remote"]))
	add(kindHybrid, takesYesNo(fl, true) && containsAny(padded, vocab.contains["hybrid"]))
	if takesYesNo(fl, false) {
		if company, ok := employerOf(fl.Label); ok {
			found = append(found, standard{kindEmployer, company})
		}
		if company, ok := appliedOf(fl.Label, padded); ok {
			found = append(found, standard{kindApplied, company})
		}
	}
	if len(found) != 1 {
		return standard{}
	}
	return found[0]
}

func takesYesNo(fl formread.Field, anyChoice bool) bool {
	switch fl.Kind {
	case formread.KindYesNo:
		return true
	case formread.KindChoice:
		return anyChoice || plainYesNo(fl)
	case formread.KindShortText:
		for _, w := range strings.Fields(text.Key(fl.Label)) {
			if _, err := strconv.Atoi(w); err != nil {
				return listed("auxiliaries", w)
			}
		}
	}
	return false
}

func companyIn(rest string) (string, bool) {
	if i := strings.IndexAny(rest, "?!;:"); i >= 0 {
		rest = rest[:i]
	}
	words := strings.Fields(rest)
	if n := len(words); n > 0 && strings.EqualFold(words[n-1], "before") {
		words = words[:n-1]
	}
	if strings.Contains(rest, ",") || slices.ContainsFunc(words, func(w string) bool { w = strings.ToLower(w); return w == "or" || w == "and" }) {
		return "", false
	}
	rest = strings.Join(words, " ")
	switch {
	case listed("company_words", text.Key(rest)):
		return "", true
	case rest != "" && text.ProperName(rest):
		return rest, true
	}
	return "", false
}

func askedAbout(re *regexp.Regexp, label string) (lead, rest string, ok bool) {
	m := re.FindStringSubmatchIndex(label)
	if m == nil {
		return "", "", false
	}
	lead, rest = text.Key(label[m[2]:m[3]]), label[m[4]:m[5]]
	before := strings.Fields(text.Key(label[:m[0]]))
	if len(before) == 0 {
		return lead, rest, listed("openings", lead)
	}
	words := strings.Fields(lead)
	for i, w := range words {
		if most, verb := vocab.verbGap[w]; verb {
			you := len(before) - 1
			for you >= 0 && before[you] != "you" {
				you--
			}
			if you < 0 {
				return lead, rest, false
			}
			between := append(slices.Clone(before[you+1:]), words[:i]...)
			return lead, rest, len(between) <= most && !slices.ContainsFunc(between, func(w string) bool { return !listed("user_fillers", w) })
		}
	}
	asked := " " + strings.Join(before, " ")
	return lead, rest, slices.ContainsFunc(vocab.contains["former_asks"], func(a string) bool { return strings.HasSuffix(asked+" ", a) })
}

func employerOf(label string) (string, bool) {
	lead, rest, ok := askedAbout(vocab.employer, label)
	switch {
	case !ok:
		return "", false
	case strings.Trim(rest, "?.!: ") == "":
		return "", lead == "former employee"
	}
	return companyIn(rest)
}

func appliedOf(label, padded string) (string, bool) {
	_, rest, ok := askedAbout(vocab.applied, label)
	if !ok || !containsAny(padded, vocab.contains["applied_cues"]) {
		return "", false
	}
	return companyIn(rest)
}

func placeCondition(label string, known Known) []string {
	m := vocab.condition.FindStringSubmatch(label)
	if m == nil || known.Countries == nil {
		return nil
	}
	return known.Countries(m[1])
}

func residence(known Known) (string, []string) {
	where := ""
	if vals := known.Values["country"]; len(vals) > 0 {
		where = vals[0].Text
	}
	return where, known.Countries(where)
}

func conditionNote(condition []string, known Known) string {
	where, here := residence(known)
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

func answerField(fl formread.Field, known Known, saved map[string]QA, st setting) (a Answer, toRest, open bool, err error) {
	key := KeyOf(fl.Label, fl.Kind, fl.Options)
	switch {
	case fl.Kind == formread.KindCustom:
		return Answer{Note: noteCustomControl}, false, false, nil
	case extensionAnswerKeys[key]:
		return Answer{ExtensionKey: key, ExtensionOptions: extOptionCodes(key, fl.Options, known), Note: noteExtensionFill}, false, false, nil
	case vocab.sensitive[key]:
		return Answer{Note: noteAnswerInForm}, false, false, nil
	case key == "resume":
		return Answer{Note: noteCV}, false, false, nil
	case fl.Kind == formread.KindFile:
		return Answer{Note: noteFile}, false, false, nil
	case key == "consent":
		return Answer{Note: noteConsent}, false, false, nil
	case key == "how_heard":
		return Answer{Note: noteHowHeard}, false, false, nil
	}
	std := standardOf(fl, key)
	condition := placeCondition(fl.Label, known)
	if std.kind != "" || len(condition) > 0 {
		if a, ok := fromSaved(fl, saved); ok {
			return a, false, false, nil
		}
	}
	if len(condition) > 0 {
		if note := conditionNote(condition, known); note != "" {
			return Answer{Note: note}, false, false, nil
		}
	}
	if std.kind != "" {
		if st.listing {
			return Answer{}, false, false, nil
		}
		a, err := standardAnswer(fl, key, std, known, st)
		return a, false, false, err
	}
	if vals := known.Values[key]; len(vals) > 0 {
		return fromMyData(fl, key, vals, ""), false, false, nil
	}
	if a, ok := fromSaved(fl, saved); ok {
		return a, false, leftOpen(key), nil
	}
	if leftOpen(key) {
		return Answer{Note: noteNoAnswerYet}, true, true, nil
	}
	return Answer{Note: noteNotInMyData}, false, false, nil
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

func standardAnswer(fl formread.Field, key string, std standard, known Known, st setting) (Answer, error) {
	switch std.kind {
	case kindUnclear:
		return leftToUser(noteUnclear), nil
	case kindFollowOn:
		return followOnAnswer(fl, key, known, st), nil
	case kindAuthorization:
		return authorizationAnswer(fl, key, known, st), nil
	case kindCountries:
		return countriesAnswer(fl, known, st), nil
	case kindRelocation, kindRemote, kindHybrid:
		return profileAnswer(fl, std.kind, st), nil
	case kindEmployer:
		return employerAnswer(fl, std, known, st), nil
	}
	if st.v.ID == 0 {
		return leftToUser(noteNoProfile), nil
	}
	applied, err := known.AppliedTo(cmp.Or(std.company, st.v.Company), st.v.ID)
	if err != nil || !applied {
		return leftToUser(noteNoEarlierApplied), err
	}
	return yesNo(fl, "applied_before", true), nil
}

func authorizationAnswer(fl formread.Field, key string, known Known, st setting) Answer {
	if !known.Authorizations {
		return leftToUser(noteNotInMyData)
	}
	codes := known.Countries(fl.Label)
	switch {
	case len(codes) > 0:
	case AsksResidence(fl.Label):
		if _, codes = residence(known); len(codes) == 0 {
			return leftToUser(noteNotInMyData)
		}
	default:
		if codes = st.facts.Countries; len(codes) == 0 {
			return leftToUser(noteNoCountry)
		}
	}
	all, any := known.Covered(codes)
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
		if strings.HasPrefix(st.chosen.Note, noteLeftPrefix) {
			return leftToUser(st.chosen.Note)
		}
		return leftToUser(noteNoLocation)
	}
	var codes []string
	for _, v := range st.chosen.Values {
		got := countryOf(known, v)
		if len(got) == 0 {
			return leftToUser(noteNotACountry)
		}
		codes = append(codes, got...)
	}
	if !known.Authorizations {
		return leftToUser(noteNotInMyData)
	}
	all, _ := known.Covered(codes)
	return yesNo(fl, key, all == (key == "work_authorization"))
}

func countryOf(known Known, text string) []string {
	codes := slices.Clone(known.Countries(text))
	slices.Sort(codes)
	if codes = slices.Compact(codes); len(codes) == 1 {
		return codes
	}
	return nil
}

func countriesAnswer(fl formread.Field, known Known, st setting) Answer {
	if len(st.facts.Countries) == 0 || known.Countries == nil {
		return leftToUser(noteNoCountry)
	}
	var picked []string
	for _, o := range fl.Options {
		if slices.ContainsFunc(countryOf(known, o), func(c string) bool { return slices.Contains(st.facts.Countries, c) }) {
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
