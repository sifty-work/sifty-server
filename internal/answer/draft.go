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

const retryLine = "The previous reply left \"values\" empty for the questions below. \"values\" must hold the full text of the answer.\n"

func (d Drafter) Complete(ctx context.Context, v Vacancy, k Known, f formread.Form, _ Answers) (Answers, error) {
	out := Answers{}
	todo := f.Fields
	vacancy, candidate := contextParts(v, k)
	given := givenOf(vacancy, candidate)
	for round := 0; round < 2 && len(todo) > 0; round++ {
		retry := ""
		if round == 1 {
			retry = retryLine
		}
		reply, err := d.ask(ctx, v, k, todo, retry)
		if err != nil {
			if round == 0 || ctx.Err() != nil {
				return nil, err
			}
			break
		}
		todo = settle(reply, todo, k, given, out)
	}
	return out, nil
}

func (d Drafter) ask(ctx context.Context, v Vacancy, k Known, fields []formread.Field, retry string) (draftReply, error) {
	task := models.NamedTask("draft_answers")
	questions := make([]question, len(fields))
	for i, fl := range fields {
		questions[i] = question{fl.ID, fl.Label, fl.Kind, fl.Required, fl.Options}
	}
	asked, _ := json.Marshal(questions)
	var reply draftReply
	prompt := task.Prompt + "\n" + Context(v, k) + "\nCANDIDATE FIELDS WITH A VALUE\n" + usable(k) + "\n" + retry + "\nQUESTIONS\n" + string(asked) + "\n"
	_, err := task.Ask(ctx, d.Model, prompt, models.Asks, &reply)
	return reply, err
}

func settle(reply draftReply, fields []formread.Field, k Known, given haystack, out Answers) []formread.Field {
	byKey := map[string]formread.Field{}
	for _, fl := range fields {
		byKey[fl.ID] = fl
	}
	done := map[string]bool{}
	for _, r := range reply.Answers {
		if fl, ok := byKey[r.Key]; ok && !done[fl.ID] {
			if a, ok := draftAnswer(fl, r, k, given); ok {
				out[fl.ID], done[fl.ID] = a, true
			}
		}
	}
	return slices.DeleteFunc(slices.Clone(fields), func(fl formread.Field) bool { return done[fl.ID] })
}

func draftAnswer(fl formread.Field, r draftEntry, k Known, given haystack) (Answer, bool) {
	if vals := k.Values[r.Use]; r.Use != "" && len(vals) > 0 && !vocab.sensitive[r.Use] && !isChoice(fl.Kind, fl.Options) && fl.Kind != formread.KindYesNo {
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

func Context(v Vacancy, k Known) string {
	vacancy, candidate := contextParts(v, k)
	return vacancy + candidate
}

func contextParts(v Vacancy, k Known) (string, string) {
	clean := Scrubber(k)
	var sb strings.Builder
	sb.WriteString("\n\nCANDIDATE\n" + clean(k.Evidence) + "\n")
	var own []string
	_, open := saved(k, func(q QA) bool { return leftOpen(KeyOf(q.Question, "", nil)) })
	for _, q := range open {
		own = append(own, maskCompany("Q: "+q.Question+"\nA: "+q.Answer, q.Company, v.Company))
	}
	if len(own) > 0 {
		sb.WriteString("\nCANDIDATE'S OWN ANSWERS\n" + clean(strings.Join(own, "\n\n")) + "\n")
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
		sb.WriteString("\nTHE CANDIDATE'S OWN WORDS\n" + clean(strings.Join(words, "\n\n")) + "\n")
	}
	return "\nVACANCY\nTitle: " + v.Title + "\nCompany: " + v.Company + "\n\n" + v.Text, sb.String()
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

type haystack struct{ vacancy, candidate string }

func givenOf(vacancy, candidate string) haystack {
	return haystack{text.Key(vacancy), text.Key(candidate)}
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
