package answer

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/text"
)

type Reviser struct{ Model models.Model }

type Revision struct {
	Values   []string
	Note     string
	Question string
	Facts    []string
	formread.Basis
}

type reviseReply struct {
	Values   []string `json:"values"`
	Note     string   `json:"note"`
	Question string   `json:"question"`
	Facts    []string `json:"facts"`
	Asks     []string `json:"asks"`
	Sources  []string `json:"sources"`
}

const removedMark = "[removed]"

func (r Reviser) Revise(ctx context.Context, v Vacancy, k Known, field formread.Field, onScreen []string, asked, askedAbout, message string) (Revision, error) {
	task := models.NamedTask("rewrite_answer")
	shown, _ := json.Marshal(question{field.ID, field.Label, field.Kind, field.Required, field.Options})
	screen, _ := json.Marshal(append([]string{}, onScreen...))
	said := message
	if asked = strings.TrimSpace(asked); asked != "" {
		said = "You asked: " + asked + "\nThe candidate answers: " + message
		if askedAbout = strings.TrimSpace(askedAbout); askedAbout != "" {
			said = "The candidate wrote: " + askedAbout + "\n" + said
		}
	}
	clean := Scrubber(k)
	parts, vacancy, candidate := contextParts(v, k)
	parts = append(parts,
		models.Part{Name: "QUESTION OF THE FORM", Text: clean(string(shown))},
		models.Part{Name: "ON SCREEN", Text: clean(string(screen))},
		models.Part{Name: "MESSAGE", Text: clean(said), Request: true},
	)
	given := givenOf(vacancy, candidate+"\n\n"+clean(strings.Join(onScreen, "\n"))+"\n\n"+clean(said), v.Company)
	var reply reviseReply
	used, err := task.Ask(ctx, r.Model, parts, models.Asks, &reply)
	if err != nil {
		return Revision{}, err
	}
	if given.foreign(field, reply.Values) {
		if used < models.Asks {
			if _, err := task.Ask(ctx, r.Model, parts, models.Asks-used, &reply); err != nil {
				return Revision{}, err
			}
		}
		if given.foreign(field, reply.Values) {
			return Revision{}, task.Refuse("the rewritten answer holds an address the candidate's data does not hold")
		}
	}
	out := Revision{Question: strings.TrimSpace(reply.Question), Note: strings.TrimSpace(reply.Note), Values: proposed(field, reply.Values)}
	switch {
	case len(out.Values) > 0:
		out.Basis = basisOf(reply.Asks, reply.Sources, given)
	case len(reply.Values) > 0:
		out.Note = ""
	}
	for _, f := range reply.Facts {
		if f = strings.TrimSpace(f); firstPerson(f) && !strings.Contains(f, removedMark) {
			out.Facts = append(out.Facts, f)
		}
	}
	return out, nil
}

var firstWords = []string{"i", "my", "me", "я", "мой", "моя", "моё", "мое", "мои", "мне", "меня"}

func firstPerson(s string) bool {
	w := strings.Fields(text.Key(s))
	return len(w) > 0 && (slices.Contains(firstWords, w[0]) || len(w) > 1 && w[0] == "у" && w[1] == "меня")
}

func proposed(fl formread.Field, values []string) []string {
	var out []string
	for _, s := range values {
		if s = strings.TrimSpace(s); s != "" {
			out = append(out, s)
		}
	}
	if len(out) == 0 || !isChoice(fl.Kind, fl.Options) {
		if len(out) > 1 {
			out = []string{strings.Join(out, " ")}
		}
		return out
	}
	wanted := make([]Value, len(out))
	for i, s := range out {
		wanted[i] = Value{Text: s}
	}
	picked, _ := pick(fl.Kind, fl.Options, wanted)
	return picked
}
