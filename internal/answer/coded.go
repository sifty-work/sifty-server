package answer

import (
	"context"
	"regexp"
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
	noteCustomField   = "Fill this on the form; Sifty cannot read this control."
)

var extensionAnswerKeys = map[string]bool{
	"gender": true, "race": true, "ethnicity": true, "disability": true, "veteran": true,
}

type Coded struct {
	Data Data
	Rest Rest
}

func (c Coded) Answer(ctx context.Context, v Vacancy, f formread.Form, have Answers) (Answers, error) {
	known, err := c.Data.Known(ctx)
	if err != nil {
		return nil, err
	}
	picked := savedQA(known, v.Company)
	out := Answers{}
	var left []formread.Field
	for _, fl := range f.Fields {
		if h, ok := have[fl.ID]; ok && h.Source == formread.SourceUser {
			out[fl.ID] = h
			continue
		}
		a, toRest, _ := answerField(fl, known, picked)
		if h, ok := have[fl.ID]; toRest && ok && len(h.Values) > 0 && (h.Source == formread.SourceDrafted || h.Source == SourceMyData) {
			a, toRest = h, false
		}
		out[fl.ID] = a
		if toRest {
			left = append(left, fl)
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
	if fl.Source == string(SourceMyData) || fl.Source == formread.SourceUser {
		return true
	}
	_, _, open := answerField(fl, known, savedQA(known, company))
	return open
}

func leftOpen(key string) bool { return key == "" || vocab.drafted[key] }

func answerField(fl formread.Field, known Known, saved map[string]QA) (a Answer, toRest, open bool) {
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
	case fl.Kind == formread.KindCustom:
		return Answer{Note: noteCustomField}, false, false
	case key == "consent":
		return Answer{Note: noteConsent}, false, false
	case key == "how_heard":
		return Answer{Note: noteHowHeard}, false, false
	}
	authNote := ""
	vals := known.Values[key]
	if (key == "work_authorization" || key == "sponsorship") && known.Authorized != nil {
		if eligible, note, ok := known.Authorized(fl.Label); ok {
			yesNo := "No"
			if eligible == (key == "work_authorization") {
				yesNo = "Yes"
			}
			vals, authNote = []Value{{Text: yesNo}}, note
		}
	}
	if len(vals) > 0 {
		return fromMyData(fl, key, vals, authNote), false, false
	}
	if q, ok := saved[text.Key(fl.Label)]; ok && !vocab.sensitive[key] {
		val := Value{Text: strings.TrimSpace(q.Answer)}
		basis := formread.Basis{Sources: []string{"Questions & Answers · " + q.Question}}
		if !isChoice(fl.Kind, fl.Options) {
			return Answer{Values: []string{val.Text}, Source: SourceQA, Basis: basis}, false, leftOpen(key)
		}
		if picked, ok := pick(fl.Kind, fl.Options, []Value{val}); ok {
			return Answer{Values: picked, Source: SourceQA, Basis: basis}, false, leftOpen(key)
		}
	}
	if leftOpen(key) {
		return Answer{Note: noteNoAnswerYet}, true, true
	}
	return Answer{Note: noteNotInMyData}, false, false
}
