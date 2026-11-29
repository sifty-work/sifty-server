package listing

import (
	"regexp"
	"strings"
)

const modeWords = `(?:remote|worldwide|anywhere|global|fully|first|only|100%)(?:[\s,/]+(?:remote|worldwide|anywhere|global|fully|first|only|100%))*`

var (
	modeTail = regexp.MustCompile(`(?i)(?:\s[-–|]\s+` + modeWords + `|\s*\(\s*` + modeWords + `\s*\))\s*$`)
	modeOnly = regexp.MustCompile(`(?i)^\s*(?:` + modeWords + `)?\s*$`)
)

func Identity(company, title string) string {
	if loc := modeTail.FindStringIndex(title); loc != nil && !modeOnly.MatchString(title[:loc[0]]) {
		title = title[:loc[0]]
	}
	return normaliseIdPart(company) + "|" + normaliseIdPart(title)
}

func normaliseIdPart(s string) string {
	s = strings.ToLower(s)
	s = applyPhrases(s)
	return strings.TrimSpace(FTSNorm(s))
}

type phrase struct{ from, to string }

var phrases = []phrase{
	{"chief technology officer", "cto"},
	{"artificial intelligence", "ai"},
	{"technical lead", "tech lead"},
	{"node.js", "nodejs"},
	{"web3.js", "web3js"},
	{"layer 2", "l2"},
}

func applyPhrases(s string) string {
	for _, p := range phrases {
		s = strings.ReplaceAll(s, p.from, p.to)
	}
	return s
}
