package answer_test

import (
	"testing"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/formread"
)

func TestPastedFieldsAreLongText(t *testing.T) {
	fields := []formread.Field{
		{Label: "Tell us about a project you are proud of", Kind: formread.KindShortText},
		{Label: "Phone", Kind: formread.KindShortText},
		{Label: "Experience level", Kind: formread.KindShortText, Options: []string{"Entry", "Mid", "Senior"}},
	}
	answer.ClassifyPasted(fields)

	if fields[0].Kind != formread.KindLongText {
		t.Errorf("unknown-label open field: got kind %q, want %q", fields[0].Kind, formread.KindLongText)
	}
	if fields[1].Kind != formread.KindShortText {
		t.Errorf("known-label field: got kind %q, want %q", fields[1].Kind, formread.KindShortText)
	}
	if fields[2].Kind != formread.KindShortText {
		t.Errorf("field with options: got kind %q, want %q", fields[2].Kind, formread.KindShortText)
	}
}
