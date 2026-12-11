package text

import (
	_ "embed"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

//go:embed legal_suffixes.txt
var legalSuffixList string

//go:embed job-nouns.txt
var JobNouns []byte

var legalSuffixes, jobNouns = words(legalSuffixList), words(string(JobNouns))

func words(list string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(list) {
		m[w] = true
	}
	return m
}

func IsLegalSuffix(word string) bool { return legalSuffixes[word] }

func IsJobNoun(word string) bool { return jobNouns[word] || jobNouns[strings.TrimSuffix(word, "s")] }

func CompanyWords(name string) []string {
	words := strings.Fields(Key(name))
	for len(words) > 1 && legalSuffixes[words[len(words)-1]] {
		words = words[:len(words)-1]
	}
	return words
}

type folded struct {
	str     string
	offsets []int
}

func normRune(r rune) rune {
	switch r {
	case '‘', '’', '‚', '‛', '′', 'ʼ', '`', '´':
		return '\''
	case '“', '”', '„', '‟', '″', '«', '»':
		return '"'
	case '‐', '‑', '‒', '–', '—', '―', '−':
		return '-'
	case '\u200B', '\u200C', '\u200D', '\u2060', '\uFEFF', '\u00AD':
		return 0
	}
	if unicode.IsSpace(r) {
		return ' '
	}
	return r
}

func Fold(s string) string { return fold(s).str }

func SplitCamelCase(s string) string {
	if strings.ContainsRune(s, ' ') {
		return s
	}
	runes := []rune(s)
	var b strings.Builder
	for i, r := range runes {
		if i > 0 && unicode.IsUpper(r) && unicode.IsLower(runes[i-1]) {
			end := i + 1
			for end < len(runes) && !unicode.IsUpper(runes[end]) {
				end++
			}
			if end-i >= 4 {
				b.WriteByte(' ')
			}
		}
		b.WriteRune(r)
	}
	return b.String()
}

func Key(s string) string {
	var b strings.Builder
	space := true
	for _, r := range strings.ToLower(Fold(s)) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			space = false
		} else if !space {
			b.WriteByte(' ')
			space = true
		}
	}
	return strings.TrimRight(b.String(), " ")
}

func fold(text string) folded {
	var sb strings.Builder
	var offsets []int
	prevSpace := true
	for i, r := range text {
		n := normRune(r)
		if n == 0 {
			continue
		}
		if n == ' ' {
			if prevSpace {
				continue
			}
			prevSpace = true
		} else {
			prevSpace = false
		}
		nb, _ := sb.WriteRune(n)
		for j := 0; j < nb; j++ {
			offsets = append(offsets, i)
		}
	}
	s := sb.String()
	for len(s) > 0 && s[len(s)-1] == ' ' {
		s = s[:len(s)-1]
		offsets = offsets[:len(offsets)-1]
	}
	return folded{str: s, offsets: offsets}
}

func LocateQuote(source, quote string) (start, end int, ok bool) {
	needle := fold(quote)
	if utf8.RuneCountInString(needle.str) < 3 {
		return 0, 0, false
	}
	hay := fold(source)
	at := strings.Index(hay.str, needle.str)
	if at < 0 {
		return 0, 0, false
	}
	last := hay.offsets[at+len(needle.str)-1]
	_, sz := utf8.DecodeRuneInString(source[last:])
	return hay.offsets[at], last + sz, true
}

func Spans(source, phrase string) [][2]int {
	want := strings.Fields(Key(phrase))
	hay := fold(source)
	type word struct {
		key      string
		from, to int
	}
	var words []word
	start := -1
	for i, r := range hay.str + " " {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			words = append(words, word{strings.ToLower(hay.str[start:i]), start, i})
			start = -1
		}
	}
	var spans [][2]int
	for i := 0; len(want) > 0 && i+len(want) <= len(words); {
		if !slices.EqualFunc(want, words[i:i+len(want)], func(w string, x word) bool { return w == x.key }) {
			i++
			continue
		}
		last := hay.offsets[words[i+len(want)-1].to-1]
		_, size := utf8.DecodeRuneInString(source[last:])
		spans = append(spans, [2]int{hay.offsets[words[i].from], last + size})
		i += len(want)
	}
	return spans
}

func ProperName(phrase string) bool {
	for i, w := range strings.Fields(phrase) {
		if r := []rune(w)[0]; !unicode.IsUpper(r) && (i == 0 || (w != "of" && w != "and" && w != "the")) {
			return false
		}
	}
	return true
}
