package answer

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/text"
)

var wordLimit = regexp.MustCompile(`(?i)\b(\d{1,5})[\s-]*words?\b`)

var minimum = regexp.MustCompile(`(?i)(?:at least|minimum(?: of)?|min\.?)\s*$`)

func Limit(label string) int {
	for _, m := range wordLimit.FindAllStringSubmatchIndex(label, -1) {
		if n, err := strconv.Atoi(label[m[2]:m[3]]); err == nil && n > 0 && !minimum.MatchString(label[:m[0]]) {
			return n
		}
	}
	return 0
}

func Annotate(fields []formread.Field) {
	for i := range fields {
		f := &fields[i]
		f.Limit, f.Generic, f.Long, f.Confirm = Limit(f.Label), Generic(f.Values), Long(*f), ToConfirm(*f)
	}
}

func words(f formread.Field) int { return len(strings.Fields(strings.Join(f.Values, " "))) }

func Long(f formread.Field) bool {
	return f.Kind == formread.KindLongText || f.Kind == formread.KindShortText && words(f) > 12
}

func ToConfirm(f formread.Field) bool {
	n := words(f)
	return f.Source == formread.SourceDrafted && !f.Ready && n > 0 && (isChoice(f.Kind, f.Options) || n <= 12)
}

func Generic(values []string) []string {
	padded := " " + text.Key(strings.Join(values, " ")) + " "
	out := []string{}
	for _, p := range vocab.generic {
		if strings.Contains(padded, " "+text.Key(p)+" ") {
			out = append(out, p)
		}
	}
	return out
}
