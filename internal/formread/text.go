package formread

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"

	"github.com/sifty-works/sifty-server/internal/apperr"
	fold "github.com/sifty-works/sifty-server/internal/text"
)

var (
	requiredMark = regexp.MustCompile(`(?i)\s*(\*+|\(required\))\s*$`)
	listMark     = regexp.MustCompile(`^\s*(\d+[.)]|[-•*])\s+`)
)

const maxShortWords = 6

func NewField(label string, required bool, options []string) Field {
	sum := sha256.Sum256([]byte(fold.Fold(label)))
	f := Field{ID: "p" + hex.EncodeToString(sum[:5]), Label: label, Kind: KindShortText, Required: required, Options: []string{}}
	if len(options) > 1 {
		f.Kind, f.Options = KindChoice, options
	}
	return f
}

func Pasted(fields []Field) ([]Field, error) {
	var out []Field
	seen := map[string]bool{}
	for _, f := range fields {
		if label := strings.TrimSpace(f.Label); label != "" {
			if n := NewField(label, f.Required, f.Options); !seen[n.ID] {
				seen[n.ID] = true
				out = append(out, n)
			}
		}
	}
	if len(out) == 0 {
		return nil, apperr.Invalid{Message: "Add at least one question."}
	}
	return out, nil
}

func short(s string) bool { return len(strings.Fields(s)) <= maxShortWords }

func ReadText(text string, known, control func(label string) bool) []Field {
	var out []Field
	var open *Field
	var options []string
	flush := func() {
		if open != nil {
			out = append(out, NewField(open.Label, open.Required, options))
		}
		open, options = nil, nil
	}
	for _, line := range append(strings.Split(text, "\n"), "") {
		line = strings.TrimSpace(line)
		plain := listMark.ReplaceAllString(line, "")
		label := strings.TrimSpace(requiredMark.ReplaceAllString(plain, ""))
		required := requiredMark.MatchString(plain)
		skip := control(label)
		question := !skip && label != "" && (required || strings.HasSuffix(label, "?") || (short(label) && !strings.HasSuffix(label, ".") && known(label)))
		if open != nil && !question && !skip && line != "" && short(line) {
			options = append(options, plain)
			continue
		}
		flush()
		if question {
			open = &Field{Label: label, Required: required}
		}
	}
	return out
}
