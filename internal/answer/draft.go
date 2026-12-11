package answer

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/text"
)

const (
	noteBadChoice   = "The drafted answer is not one of the options"
	noteNotAbout    = "Not drafted: this does not ask about you. It asks: "
	notePlaceholder = "Add: the fact this answer needs"
)

var placeholder = regexp.MustCompile(`(?i)\[another company\]|\[\p{L}+(?: \p{L}+){3,}\]`)

type Drafter struct{ Model models.Model }

type question struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Options  []string `json:"options,omitempty"`
}

type draftEntry struct {
	Key     string   `json:"key"`
	Values  []string `json:"values"`
	Asks    []string `json:"asks"`
	Sources []string `json:"sources"`
	Note    string   `json:"note"`
	Use     string   `json:"use"`
	Skip    bool     `json:"skip"`
}

type draftReply struct {
	Answers []draftEntry `json:"answers"`
}

const saidLimit = 6000

const retryLine = "The previous reply left \"values\" empty, or wrote in them a web address, domain or e-mail address that the CANDIDATE part does not hold, for the questions below. \"values\" must hold the full text of the answer, with only what the candidate data states."

func (d Drafter) Complete(ctx context.Context, v Vacancy, k Known, f formread.Form, _ Answers) (Answers, error) {
	out := Answers{}
	todo := f.Fields
	material, vacancy, candidate := contextParts(v, k)
	material = append(material, models.Part{Name: "CANDIDATE FIELDS WITH A VALUE", Text: usable(k)})
	given := givenOf(vacancy, candidate, v.Company)
	for round := 0; round < 2 && len(todo) > 0; round++ {
		reply, err := d.ask(ctx, material, todo, round == 1)
		if err != nil {
			if round == 0 || ctx.Err() != nil {
				return nil, err
			}
			break
		}
		var refused []string
		todo, refused = settle(reply, todo, k, given, out)
		if round == 1 && len(refused) > 0 {
			return nil, models.NamedTask("draft_answers").Refuse("the answer to " + strings.Join(refused, ", ") + " holds an address the candidate's data does not hold")
		}
	}
	return out, nil
}

func (d Drafter) ask(ctx context.Context, material []models.Part, fields []formread.Field, retry bool) (draftReply, error) {
	task := models.NamedTask("draft_answers")
	if retry {
		task.Prompt = strings.TrimRight(task.Prompt, "\n") + "\n\n" + retryLine
	}
	questions := make([]question, len(fields))
	for i, fl := range fields {
		questions[i] = question{fl.ID, fl.Label, fl.Kind, fl.Required, fl.Options}
	}
	asked, _ := json.Marshal(questions)
	var reply draftReply
	parts := append(slices.Clone(material), models.Part{Name: "QUESTIONS", Text: string(asked)})
	_, err := task.Ask(ctx, d.Model, parts, models.Asks, &reply)
	return reply, err
}

func settle(reply draftReply, fields []formread.Field, k Known, given haystack, out Answers) ([]formread.Field, []string) {
	byKey := map[string]formread.Field{}
	for _, fl := range fields {
		byKey[fl.ID] = fl
	}
	done := map[string]bool{}
	var refused []string
	for _, r := range reply.Answers {
		if fl, ok := byKey[r.Key]; ok && !done[fl.ID] {
			if !r.Skip && !usesMyData(fl, r, k) && given.foreign(fl, r.Values) {
				refused = append(refused, fl.ID)
				continue
			}
			if a, ok := draftAnswer(fl, r, k, given); ok {
				out[fl.ID], done[fl.ID] = a, true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(fields), func(fl formread.Field) bool { return done[fl.ID] }), slices.DeleteFunc(refused, func(id string) bool { return done[id] })
}

func usesMyData(fl formread.Field, r draftEntry, k Known) bool {
	return r.Use != "" && len(k.Values[r.Use]) > 0 && !vocab.sensitive[r.Use] && !isChoice(fl.Kind, fl.Options) && fl.Kind != formread.KindYesNo
}

func draftAnswer(fl formread.Field, r draftEntry, k Known, given haystack) (Answer, bool) {
	if usesMyData(fl, r, k) {
		vals := k.Values[r.Use]
		if !containsAny(" "+text.Key(fl.Label)+" ", vocab.named[r.Use]) {
			return Answer{}, true
		}
		return fromMyData(fl, r.Use, vals, ""), true
	}
	note := strings.TrimSpace(r.Note)
	var values []string
	for _, s := range r.Values {
		s = strings.TrimSpace(s)
		s = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(s, "Has:"), "Does not have:"))
		switch {
		case strings.HasPrefix(s, "Add:"):
			if !strings.HasPrefix(note, "Add:") {
				note = s
			}
		case s != "":
			values = append(values, s)
		}
	}
	required := fl.Required && (isChoice(fl.Kind, fl.Options) || fl.Kind == formread.KindYesNo)
	switch {
	case r.Skip && note == "":
		return Answer{}, false
	case r.Skip:
		return Answer{Note: noteNotAbout + note}, true
	case len(values) == 0 && strings.HasPrefix(note, "Add:"):
		return Answer{Note: note}, true
	case len(values) == 0:
		return Answer{}, false
	case required && (strings.HasPrefix(note, "Add:") || len(r.Sources) == 0):
		if !strings.HasPrefix(note, "Add:") {
			note = notePlaceholder
		}
		return Answer{Note: note}, true
	case isChoice(fl.Kind, fl.Options):
		wanted := make([]Value, len(values))
		for i, s := range values {
			wanted[i] = Value{Text: s}
		}
		if picked, ok := pick(fl.Kind, fl.Options, wanted); ok {
			return Answer{Values: picked, Source: formread.SourceDrafted, Note: note, Basis: basisOf(r.Asks, r.Sources, given)}, true
		}
		return Answer{Note: noteBadChoice}, true
	}
	joined := strings.Join(values, " ")
	if placeholder.MatchString(joined) {
		if note == "" {
			note = notePlaceholder
		}
		return Answer{Note: note}, true
	}
	basis := basisOf(r.Asks, r.Sources, given)
	if fl.Kind != formread.KindYesNo && !aboutCandidate(basis) {
		if note == "" {
			note = notePlaceholder
		}
		return Answer{Note: note}, true
	}
	return Answer{Values: []string{joined}, Source: formread.SourceDrafted, Note: note, Basis: basis}, true
}

func fromVacancy(where string) bool {
	return strings.EqualFold(strings.TrimSpace(where), "vacancy")
}

func aboutCandidate(b formread.Basis) bool {
	return slices.ContainsFunc(b.Sources, func(s string) bool {
		where, _, _ := strings.Cut(s, " · ")
		return !fromVacancy(where)
	})
}

func usable(k Known) string {
	var names []string
	for key, vals := range k.Values {
		if len(vals) > 0 && !vocab.sensitive[key] {
			names = append(names, key)
		}
	}
	slices.Sort(names)
	return strings.Join(names, ", ")
}

func contextParts(v Vacancy, k Known) ([]models.Part, string, string) {
	clean := Scrubber(k)
	vacancy := "Title: " + v.Title + "\nCompany: " + v.Company + "\n\n" + v.Text
	parts := []models.Part{{Name: "VACANCY", Text: vacancy}, {Name: "CANDIDATE", Text: clean(k.Evidence)}}
	candidate := []string{parts[1].Text}
	var own []string
	_, open := saved(k, func(q QA) bool { return leftOpen(KeyOf(q.Question, "", nil)) })
	for _, q := range open {
		own = append(own, maskCompany("Q: "+q.Question+"\nA: "+q.Answer, q.Company, v.Company))
	}
	if len(own) > 0 {
		parts = append(parts, models.Part{Name: "CANDIDATE'S OWN ANSWERS", Text: clean(strings.Join(own, "\n\n"))})
		candidate = append(candidate, parts[len(parts)-1].Text)
	}
	var words []string
	room := saidLimit
	for _, w := range k.Said {
		r := []rune(maskCompany(w.Text, w.Company, v.Company))
		if len(r) > saidLimit {
			r = r[:saidLimit]
		}
		if len(r) > room {
			break
		}
		words, room = append(words, string(r)), room-len(r)
	}
	if len(words) > 0 {
		parts = append(parts, models.Part{Name: "THE CANDIDATE'S OWN WORDS", Text: clean(strings.Join(words, "\n\n"))})
		candidate = append(candidate, parts[len(parts)-1].Text)
	}
	return parts, vacancy, strings.Join(candidate, "\n\n")
}

func Scrubber(k Known) func(string) string {
	terms := slices.Clone(k.Contacts)
	for _, name := range k.Names {
		terms = append(terms, name)
		for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && r != '\'' && r != '-' }) {
			if len([]rune(w)) >= 3 {
				terms = append(terms, w)
			}
		}
	}
	var parts []string
	for _, t := range terms {
		if t = strings.TrimSpace(t); len([]rune(t)) >= 3 {
			p := regexp.QuoteMeta(t)
			if r := []rune(t); unicode.IsLetter(r[0]) || unicode.IsDigit(r[0]) {
				p = `\b` + p
			}
			if r := []rune(t); unicode.IsLetter(r[len(r)-1]) || unicode.IsDigit(r[len(r)-1]) {
				p += `\b`
			}
			parts = append(parts, p)
		}
	}
	if len(parts) == 0 {
		return func(s string) string { return s }
	}
	slices.SortFunc(parts, func(a, b string) int { return len(b) - len(a) })
	re := regexp.MustCompile(`(?i)` + strings.Join(parts, "|"))
	return func(s string) string { return re.ReplaceAllString(s, "[removed]") }
}

type haystack struct{ vacancy, candidate, raw string }

func givenOf(vacancy, candidate, company string) haystack {
	return haystack{text.Key(vacancy), text.Key(candidate), plainAddress(candidate + "\n" + company)}
}

func basisOf(asks, sources []string, g haystack) formread.Basis {
	tidy := func(list []string, most int) []string {
		out := []string{}
		for _, s := range list {
			if s = strings.TrimSpace(s); s != "" && !strings.Contains(s, removedMark) && len(out) < most {
				out = append(out, s)
			}
		}
		return out
	}
	found := slices.DeleteFunc(tidy(sources, 5), func(s string) bool {
		where, what, ok := strings.Cut(s, " · ")
		from := g.candidate
		if fromVacancy(where) {
			from = g.vacancy
		}
		return !ok || !strings.Contains(" "+from+" ", " "+text.Key(what)+" ")
	})
	return formread.Basis{Asks: tidy(asks, 3), Sources: found}
}
