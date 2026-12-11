package shortlistcheck

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/text"
)

var task = models.NamedTask("shortlist_check")

var checkerVersion = func() string {
	h := sha256.New()
	h.Write([]byte(task.Prompt))
	h.Write(task.Schema)
	return "shortlistcheck/1+" + hex.EncodeToString(h.Sum(nil))[:8]
}()

const (
	maxExcerptRunes = 400
	maxReasonRunes  = 300
)

type ProfileFacts = fit.ProfileView

type Answer struct {
	Requirement string `json:"requirement"`
	Verdict     string `json:"verdict"`
	Reason      string `json:"reason"`
	Excerpt     string `json:"excerpt"`
}

type Check struct {
	Answers []Answer `json:"answers"`
}

type ShortlistChecker interface {
	Check(ctx context.Context, f ProfileFacts, evidence string, v fit.Vacancy) (Check, error)
}

type Checker struct {
	Model models.Model
	Text  string
}

var verdicts = map[string]string{"met": "✓", "not_met": "✕"}

func (c Checker) Check(ctx context.Context, f ProfileFacts, evidence string, v fit.Vacancy) (Check, error) {
	open := fit.Score(f, v, fit.Rules{}).Open()
	if len(open) == 0 {
		return Check{Answers: []Answer{}}, nil
	}
	parts := buildParts(v, open, c.Text, evidence)
	answers, err := c.ask(ctx, parts, open, evidence)
	if err != nil {
		return Check{}, err
	}
	return Check{Answers: answers}, nil
}

func (c Checker) ask(ctx context.Context, parts []models.Part, open []fit.Open, evidence string) ([]Answer, error) {
	var out Check
	used, err := task.Ask(ctx, c.Model, parts, models.Asks, &out)
	if err != nil {
		return nil, err
	}
	answers := validate(out.Answers, open, evidence)
	if len(answers) == 0 && len(out.Answers) > 0 && used < models.Asks {
		if _, err := task.Ask(ctx, c.Model, parts, models.Asks-used, &out); err != nil {
			return nil, err
		}
		answers = validate(out.Answers, open, evidence)
	}
	if len(answers) == 0 && len(out.Answers) > 0 {
		return nil, task.Refuse("no answer quotes the candidate's data")
	}
	return answers, nil
}

func buildParts(v fit.Vacancy, open []fit.Open, text, evidence string) []models.Part {
	var requirements strings.Builder
	for _, line := range open {
		requirements.WriteString("- " + line.Text + "\n")
		requirements.WriteString("  level: " + line.Level + "\n")
	}
	facts, _ := json.Marshal(v)
	return []models.Part{
		{Name: "REQUIREMENTS TO DECIDE", Text: requirements.String()},
		{Name: "VACANCY FACTS", Text: string(facts)},
		{Name: "VACANCY TEXT", Text: text},
		{Name: "CANDIDATE", Text: evidence},
	}
}

func validate(in []Answer, open []fit.Open, evidence string) []Answer {
	out := []Answer{}
	seen := map[string]bool{}
	for _, a := range in {
		verdict, ok := verdicts[a.Verdict]
		line, found := FindLine(open, a.Requirement)
		reason := strings.Join(strings.Fields(a.Reason), " ")
		start, end, located := text.LocateQuote(evidence, a.Excerpt)
		if !ok || !found || !located || reason == "" || seen[line.Text] {
			continue
		}
		excerpt := strings.TrimPrefix(strings.Join(strings.Fields(evidence[start:end]), " "), "- ")
		if utf8.RuneCountInString(excerpt) > maxExcerptRunes {
			continue
		}
		if r := []rune(reason); len(r) > maxReasonRunes {
			reason = string(r[:maxReasonRunes])
		}
		seen[line.Text] = true
		out = append(out, Answer{Requirement: line.Text, Verdict: verdict, Reason: reason, Excerpt: excerpt})
	}
	return out
}

func FindLine(lines []fit.Open, name string) (fit.Open, bool) {
	for range 4 {
		want := text.Fold(name)
		for _, l := range lines {
			if text.Fold(l.Text) == want {
				return l, true
			}
		}
		shorter := withoutLastGroup(name)
		if shorter == name {
			break
		}
		name = shorter
	}
	return fit.Open{}, false
}

func withoutLastGroup(s string) string {
	s = strings.TrimSpace(s)
	for _, pair := range [][2]string{{" [", "]"}, {" (", ")"}} {
		if strings.HasSuffix(s, pair[1]) {
			if i := strings.LastIndex(s, pair[0]); i > 0 {
				return strings.TrimSpace(s[:i])
			}
		}
	}
	return s
}
