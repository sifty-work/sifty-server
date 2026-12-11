package answer

import (
	"context"
	"slices"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/text"
)

type Questioner struct{ Model func() models.Model }

func isControl(label string) bool { return vocab.controls[text.Key(label)] }

func ClassifyPasted(fields []formread.Field) {
	for i := range fields {
		if fields[i].Kind == formread.KindShortText && len(fields[i].Options) == 0 && KeyOf(fields[i].Label, "", nil) == "" {
			fields[i].Kind = formread.KindLongText
		}
	}
}

func (q Questioner) Find(ctx context.Context, pasted string) ([]formread.Field, error) {
	found := formread.ReadText(pasted, func(label string) bool { return KeyOf(label, "", nil) != "" }, isControl)
	if len(found) == 0 {
		task := models.NamedTask("extract_questions")
		var reply struct{ Questions []formread.Field }
		if _, err := task.Ask(ctx, q.Model(), []models.Part{{Name: "PASTED FORM", Text: pasted}}, models.Asks, &reply); err != nil {
			return nil, err
		}
		found = slices.DeleteFunc(reply.Questions, func(f formread.Field) bool { return isControl(f.Label) })
	}
	if out, err := formread.Pasted(found); err == nil {
		return out, nil
	}
	return []formread.Field{}, nil
}
