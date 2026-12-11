package answer

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/sifty-works/sifty-server/internal/formread"
)

const (
	labelClass = `[\p{L}\p{N}-]+`
	topLevels  = `com|net|org|io|ai|dev|app|co|xyz|info|me|tech|site|online|link`
)

var address = regexp.MustCompile(`(?i)https?://[^\s<>"'` + "`" + `]+` +
	`|\bwww\.` + labelClass + `(?:\.` + labelClass + `)*(?:/[^\s<>"'` + "`" + `]*)?` +
	`|[\p{L}\p{N}._%+-]+@` + labelClass + `(?:\.` + labelClass + `)+` +
	`|` + labelClass + `(?:\.` + labelClass + `)*\.(?:` + topLevels + `)`)

var schemeOrWWW = regexp.MustCompile(`(?i)https?://|\bwww\.`)

func plainAddress(s string) string {
	return strings.ToLower(schemeOrWWW.ReplaceAllString(s, ""))
}

func addressesIn(value string) []string {
	var found []string
	for _, at := range address.FindAllStringIndex(value, -1) {
		if r, _ := utf8.DecodeRuneInString(value[at[1]:]); isWordRune(r) {
			continue
		}
		found = append(found, strings.TrimRight(plainAddress(value[at[0]:at[1]]), ".,;:!?)]}/"))
	}
	return found
}

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' }

func heldAddress(candidate, token string) bool {
	for from := 0; token != ""; {
		i := strings.Index(candidate[from:], token)
		if i < 0 {
			return false
		}
		start, end := from+i, from+i+len(token)
		before, _ := utf8.DecodeLastRuneInString(candidate[:start])
		after, _ := utf8.DecodeRuneInString(candidate[end:])
		if (start == 0 || !isWordRune(before) && before != '.') && (end == len(candidate) || !isWordRune(after)) {
			return true
		}
		from = start + 1
	}
	return false
}

func (g haystack) foreign(fl formread.Field, values []string) bool {
	if isChoice(fl.Kind, fl.Options) {
		return false
	}
	for _, v := range values {
		if strings.HasPrefix(strings.TrimSpace(v), "Add:") {
			continue
		}
		for _, token := range addressesIn(v) {
			if !heldAddress(g.raw, token) {
				return true
			}
		}
	}
	return false
}
