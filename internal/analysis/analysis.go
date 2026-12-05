package analysis

import (
	"context"
	"fmt"
	"hash/crc32"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/facts"
	"github.com/sifty-works/sifty-server/internal/places"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/skills"
)

const Kind = "analyze_vacancy"

type Section struct {
	Name       string
	Start, End int
}

type Doc struct {
	Title, Company, Location string
	Tags                     []string
	Fields                   map[string]string
	Body                     string
	URL, ApplyURL            string
	Origin                   facts.Origin
	Original                 string
	FirstSeen                time.Time
	Sections                 []Section
	Headings                 []Span
	Facts                    []facts.Fact
	bodyLines                []Line
	linesRead                bool
}

type Worker interface {
	Name() string
	Version() int
	Produces() []facts.Kind
	Extract(ctx context.Context, doc *Doc) ([]facts.Fact, error)
}

func derivedVersion(hand int) int {
	sum := uint32(0)
	for _, data := range [][]byte{conditionsYAML, keyFactsYAML, sectionsYAML, wordsYAML, places.VocabBytes, skills.VocabBytes} {
		sum = crc32.Update(sum, crc32.IEEETable, data)
	}
	if HostRoles.Pairs != nil {
		for _, p := range HostRoles.Pairs() {
			sum = crc32.Update(sum, crc32.IEEETable, []byte(p+"\n"))
		}
	}
	return hand<<32 | int(sum)
}

var Workers = []Worker{siteFields{}, conditions{}, requirements{}, keyFacts{}}

type Loader func(ctx context.Context, id int64) (doc *Doc, version int64, ok bool, err error)

func Subject(id, version int64) string { return fmt.Sprintf("%d/%d", id, version) }

func ParseSubject(s string) (id, version int64, err error) {
	a, b, ok := strings.Cut(s, "/")
	if !ok {
		return 0, 0, fmt.Errorf("analysis: subject %q: expected <id>/<version>", s)
	}
	if id, err = strconv.ParseInt(a, 10, 64); err != nil {
		return 0, 0, fmt.Errorf("analysis: subject %q: %w", s, err)
	}
	if version, err = strconv.ParseInt(b, 10, 64); err != nil {
		return 0, 0, fmt.Errorf("analysis: subject %q: %w", s, err)
	}
	return id, version, nil
}

func Job(database *db.DB, load Loader) func(ctx context.Context, j *runner.Job) error {
	return func(ctx context.Context, j *runner.Job) error {
		id, version, err := ParseSubject(j.Subject)
		if err != nil {
			return runner.Permanent(err)
		}
		return Analyse(ctx, database, load, id, version)
	}
}

func Analyse(ctx context.Context, database *db.DB, load Loader, id, version int64) error {
	doc, current, ok, err := load(ctx, id)
	if err != nil || !ok || current != version {
		return err
	}
	doc.Origin = originOf(doc.URL, doc.ApplyURL)
	doc.Sections, doc.Headings = Split(doc)
	var all []facts.Fact
	for _, w := range Workers {
		found, err := w.Extract(ctx, doc)
		if err != nil {
			return fmt.Errorf("analysis: %s on vacancy %d: %w", w.Name(), id, err)
		}
		for _, f := range found {
			f.Vacancy, f.Version, f.Worker, f.WorkerVersion = id, version, w.Name(), w.Version()
			f.Source.Origin = doc.Origin
			doc.Facts = append(doc.Facts, f)
			all = append(all, f)
		}
	}
	chosen := effective(all)
	for _, w := range Workers {
		var mine []facts.Fact
		for _, f := range chosen {
			if f.Worker == w.Name() {
				mine = append(mine, f)
			}
		}
		marker := facts.Fact{Kind: facts.Analysed, Value: digest(mine), Source: facts.Source{Way: facts.Vocabulary, Origin: doc.Origin}, Worker: w.Name(), WorkerVersion: w.Version()}
		if err := facts.Save(ctx, database, id, version, w.Name(), append(mine, marker)); err != nil {
			return err
		}
	}
	return nil
}

func digest(fs []facts.Fact) string {
	h := fnv.New64a()
	for _, f := range fs {
		fmt.Fprintf(h, "%s\x00%s\x00%s\x00%d\x00%d\x00%s\x00%s\x01", f.Kind, f.Value, f.Flag, f.Start, f.End, f.Source.Way, f.Source.Origin)
	}
	return strconv.FormatUint(h.Sum64(), 36)
}

func Effective(all []facts.Fact) []facts.Fact { return effective(all) }

func effective(all []facts.Fact) []facts.Fact {
	inText, siteFact, textPlace, sitePlace := map[facts.Kind]bool{}, map[facts.Kind]bool{}, false, false
	named, listed, restricts, textWorldwide, worldwideRestricted, remote := map[string]bool{}, map[string]bool{}, false, false, false, false
	for _, f := range all {
		for _, c := range places.Resolve(f.Value).Countries {
			if f.Kind == facts.Place && f.Source.Way == facts.Vocabulary {
				named[c], restricts = true, restricts || f.Flag == facts.Required
			} else if f.Kind == facts.Place && f.Source.Way == facts.SiteField {
				listed[c] = true
			}
		}
		textPlace = textPlace || f.Kind == facts.Place && f.Source.Way == facts.Vocabulary && f.Value != places.Worldwide
		sitePlace = sitePlace || f.Kind == facts.Place && f.Source.Way == facts.SiteField
		if f.Kind == facts.Place && f.Source.Way == facts.Vocabulary && f.Value == places.Worldwide {
			textWorldwide = true
			worldwideRestricted = worldwideRestricted || f.Flag == facts.Required
		}
		remote = remote || f.Kind == facts.WorkMode && f.Value == "remote"
	}
	replaced := func(f facts.Fact) bool {
		cs := places.Resolve(f.Value).Countries
		return f.Kind == facts.Place && textPlace && f.Source.Way == facts.SiteField && f.End == f.Start && (len(cs) == 0 || restricts || len(listed) > max(len(named), 5) || slices.ContainsFunc(cs, func(c string) bool { return named[c] }))
	}
	if sitePlace {
		kept := make([]facts.Fact, 0, len(all))
		if remote && textWorldwide && !restricts && !worldwideRestricted {
			for _, f := range all {
				if f.Kind != facts.Place || f.Source.Way != facts.SiteField {
					kept = append(kept, f)
				}
			}
		} else {
			for _, f := range all {
				if f.Kind != facts.Place || f.Value != places.Worldwide || f.Source.Way != facts.Vocabulary {
					kept = append(kept, f)
				}
			}
		}
		all = kept
	}
	for _, f := range all {
		if replaced(f) {
			continue
		}
		inText[f.Kind] = inText[f.Kind] || f.End > f.Start
		siteFact[f.Kind] = siteFact[f.Kind] || f.Source.Way == facts.SiteField
	}
	var out []facts.Fact
	for _, f := range all {
		fieldOnly := f.Source.Way == facts.SiteField && f.End == f.Start
		switch {
		case replaced(f):
		case f.Kind == facts.Place && textPlace:
			out = append(out, f)
		case f.Source.Origin == facts.Aggregator && fieldOnly && inText[f.Kind]:
		case f.Source.Origin == facts.Employer && f.Source.Way == facts.Vocabulary && siteFact[f.Kind]:
		default:
			out = append(out, f)
		}
	}
	return out
}

type Line struct {
	Text       string
	Start, End int
}

func textLines(s string) []Line {
	var out []Line
	for at := 0; at < len(s); {
		end := strings.IndexByte(s[at:], '\n')
		if end < 0 {
			end = len(s) - at
		}
		raw := s[at : at+end]
		trimmed := strings.TrimLeft(raw, " \t\r")
		start := at + len(raw) - len(trimmed)
		trimmed = strings.TrimRight(trimmed, " \t\r")
		if trimmed != "" {
			out = append(out, Line{Text: trimmed, Start: start, End: start + len(trimmed)})
		}
		at += end + 1
	}
	return out
}

func (d *Doc) sectionOf(offset int) (Section, bool) {
	for _, s := range d.Sections {
		if offset >= s.Start && offset < s.End {
			return s, true
		}
	}
	return Section{Name: SectionIntro}, false
}

func (d *Doc) openingOrCompany(offset int) bool {
	s, _ := d.sectionOf(offset)
	return s.Name == SectionIntro || s.Name == SectionCompany || s.Name == SectionRole && len(d.Sections) > 0 && s.Start == d.Sections[0].Start
}

func (d *Doc) sectionAt(offset int) string {
	s, _ := d.sectionOf(offset)
	return s.Name
}

func (d *Doc) lines() []Line {
	if !d.linesRead {
		for _, l := range textLines(d.Original) {
			d.bodyLines = append(d.bodyLines, d.pieces(l)...)
		}
		d.linesRead = true
	}
	return d.bodyLines
}

func (d *Doc) pieces(l Line) []Line {
	var out []Line
	emit := func(from, to int) {
		text := d.Original[from:to]
		trimmed := strings.TrimLeft(text, " \t:;")
		from += len(text) - len(trimmed)
		trimmed = strings.TrimRight(trimmed, " \t\r")
		if trimmed != "" {
			out = append(out, Line{Text: trimmed, Start: from, End: from + len(trimmed)})
		}
	}
	at := l.Start
	for _, h := range d.Headings {
		if l.Start < h.End && h.Start < l.End {
			if h.Start > at {
				emit(at, min(h.Start, l.End))
			}
			at = max(at, h.End)
		}
	}
	if at < l.End {
		emit(at, l.End)
	}
	return out
}
