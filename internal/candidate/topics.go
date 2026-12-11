package candidate

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
)

var Topics = []string{"Skills and tools", "Experience and roles", "Domains", "Work conditions", "Education", "Other"}

var classifyTask = func() models.Task {
	t := models.NamedTask("classify_facts")
	t.Prompt = strings.Replace(t.Prompt, "{{topics}}", strings.Join(Topics, ", "), 1)
	return t
}()

type classified struct {
	Facts []struct {
		N                int
		Statement, Topic string
	}
	Questions []struct {
		N     int
		Group string
	}
}

type unsortedFact struct {
	key, shown, topic string
	said              int64
}

type unsorted struct {
	me        MeData
	facts     []unsortedFact
	questions []QAItem
	answers   []QAItem
	headings  []string
}

func loadUnsorted(ctx context.Context, database *db.DB, account int64) (u unsorted, err error) {
	if u.me, err = LoadMe(ctx, database, account); err != nil {
		return u, err
	}
	for _, f := range u.me.ConfirmedFacts {
		if f.Topic == "" {
			u.facts = append(u.facts, unsortedFact{key: f.Text, shown: cmp.Or(f.Wording, f.Text)})
		}
	}
	said, err := selectSaid(ctx, database, account, 0, []string{"kept"})
	if err != nil {
		return u, err
	}
	for _, s := range said {
		if s.item.Topic == "" {
			u.facts = append(u.facts, unsortedFact{shown: s.item.Text, said: s.item.ID})
		}
	}
	if u.answers, err = selectQAs(ctx, database, account); err != nil {
		return u, err
	}
	seen := map[string]bool{}
	for _, it := range u.answers {
		if it.Heading != "" {
			u.headings = append(u.headings, it.Heading)
		} else if !seen[it.Group] {
			seen[it.Group] = true
			u.questions = append(u.questions, it)
		}
	}
	return u, nil
}

func HasUnclassified(ctx context.Context, database *db.DB, account int64) (bool, error) {
	u, err := loadUnsorted(ctx, database, account)
	return len(u.facts)+len(u.questions) > 0, err
}

func ClassifyNew(ctx context.Context, database *db.DB, account int64, m models.Model, scrub func(MeData) func(string) string) error {
	u, err := loadUnsorted(ctx, database, account)
	if err != nil || len(u.facts)+len(u.questions) == 0 {
		return err
	}
	u.facts, u.questions = u.facts[:min(len(u.facts), 80)], u.questions[:min(len(u.questions), 80)]
	clean := scrub(u.me)
	parts := []models.Part{
		{Name: "FACTS", Text: classifyList(clean, len(u.facts), func(i int) string { return u.facts[i].shown })},
		{Name: "QUESTIONS", Text: classifyList(clean, len(u.questions), func(i int) string { return u.questions[i].Question })},
		{Name: "EXISTING GROUPS", Text: "- " + strings.Join(slices.Compact(slices.Sorted(slices.Values(u.headings))), "\n- ")},
	}
	var out classified
	if _, err := classifyTask.Ask(ctx, m, parts, models.Asks, &out); err != nil {
		return err
	}
	found := map[string][2]string{}
	store := func(f unsortedFact, statement string) error {
		if f.said == 0 {
			found[f.key] = [2]string{statement, f.topic}
			return nil
		}
		return setSaidTopic(ctx, database, account, f.said, statement, f.topic)
	}
	var long []unsortedFact
	for _, r := range out.Facts {
		if r.N < 1 || r.N > len(u.facts) {
			continue
		}
		f, statement := u.facts[r.N-1], strings.Join(strings.Fields(r.Statement), " ")
		f.topic = cleanTopic(r.Topic)
		if len(strings.Fields(statement)) > 8 {
			long = append(long, f)
		} else if err := store(f, statement); err != nil {
			return err
		}
	}
	for _, r := range out.Questions {
		group := strings.Join(strings.Fields(r.Group), " ")
		if r.N < 1 || r.N > len(u.questions) || group == "" {
			continue
		}
		for _, it := range u.answers {
			if it.Group == u.questions[r.N-1].Group && it.Heading == "" {
				if err := setQAHeading(ctx, database, account, it.ID, group); err != nil {
					return err
				}
			}
		}
	}
	if err := saveSorted(ctx, database, account, found); err != nil || len(long) == 0 {
		return err
	}
	shorter := classifyTask
	shorter.Prompt += "\n\nYour earlier statements for these facts were longer than 8 words."
	retry := []models.Part{{Name: "FACTS", Text: classifyList(clean, len(long), func(i int) string { return long[i].shown })}}
	var again classified
	if _, err := shorter.Ask(ctx, m, retry, models.Asks, &again); err != nil {
		return err
	}
	second := map[int]string{}
	for _, r := range again.Facts {
		if statement := strings.Join(strings.Fields(r.Statement), " "); len(strings.Fields(statement)) <= 8 {
			second[r.N-1] = statement
		}
	}
	for i, f := range long {
		if err := store(f, second[i]); err != nil {
			return err
		}
	}
	return saveSorted(ctx, database, account, found)
}

func classifyList(clean func(string) string, n int, text func(i int) string) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprintf(&sb, "%d. %s\n", i+1, strings.Join(strings.Fields(clean(text(i))), " "))
	}
	return sb.String()
}

func saveSorted(ctx context.Context, database *db.DB, account int64, found map[string][2]string) error {
	tx, err := beginTx(ctx, database)
	if err != nil {
		return fmt.Errorf("candidate: begin sort: %w", err)
	}
	defer tx.Rollback()
	me, err := LoadMe(ctx, tx, account)
	if err != nil {
		return err
	}
	for i, c := range me.ConfirmedFacts {
		if v, ok := found[c.Text]; ok && c.Topic == "" {
			me.ConfirmedFacts[i].Statement, me.ConfirmedFacts[i].Topic = v[0], v[1]
		}
	}
	if err := SaveMe(ctx, tx, account, me); err != nil {
		return err
	}
	return tx.Commit()
}

func cleanTopic(s string) string {
	i := slices.IndexFunc(Topics, func(t string) bool { return strings.EqualFold(t, strings.TrimSpace(s)) })
	return Topics[cmp.Or(i+1, len(Topics))-1]
}
