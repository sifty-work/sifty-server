package formread

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/sifty-works/sifty-server/internal/fetch"
)

var ErrNoTemplate = errors.New("formread: no form template for this address")

type Unreadable struct{ System, Reason string }

func (e Unreadable) Error() string {
	return fmt.Sprintf("formread: the %s form could not be read: %s", e.System, e.Reason)
}

type Closed struct{ System string }

func (e Closed) Error() string { return fmt.Sprintf("formread: the %s posting is closed", e.System) }

type Reader struct {
	fetcher   fetch.Fetcher
	templates Templates
}

func NewReader(f fetch.Fetcher, ts Templates) *Reader {
	return &Reader{fetcher: f, templates: ts}
}

func (r *Reader) Read(ctx context.Context, page string) (Form, error) {
	t, dataURL, ok := r.templates.match(page)
	if !ok {
		return Form{}, ErrNoTemplate
	}
	accept := "application/json"
	if t.Format == "html" {
		accept = "text/html"
	}
	resp, err := r.fetcher.Get(ctx, dataURL, fetch.Opt{Accept: accept})
	if errors.Is(err, fetch.ErrNotFound) && r.gone(ctx, page, dataURL) {
		return Form{}, Closed{System: t.System}
	}
	if errors.Is(err, fetch.ErrNotFound) || errors.Is(err, fetch.ErrBlocked) {
		return Form{}, Unreadable{System: t.System, Reason: fetch.UserText(err)}
	}
	if err != nil {
		return Form{}, err
	}
	var root any
	var fields []Field
	if t.Format == "html" {
		root, ok = parseHTML(resp.Body)
	} else {
		dec := json.NewDecoder(bytes.NewReader(resp.Body))
		dec.UseNumber()
		ok = dec.Decode(&root) == nil
	}
	if ok && t.Gone != "" && isNull(root, t.Gone, t.Decode) {
		return Form{}, Closed{System: t.System}
	}
	if ok {
		fields, ok = t.read(root)
	}
	if !ok {
		return Form{}, Unreadable{System: t.System, Reason: "The answer was not understood"}
	}
	body, _ := first(root, t.Text, t.Decode).(string)
	return Form{URL: page, System: t.System, Fields: fields, Text: body}, nil
}

func (r *Reader) gone(ctx context.Context, page, dataURL string) bool {
	if page == dataURL {
		return true
	}
	_, err := r.fetcher.Get(ctx, page, fetch.Opt{Accept: "text/html"})
	return errors.Is(err, fetch.ErrNotFound)
}

func (t *Template) read(root any) ([]Field, bool) {
	var fields []Field
	found, bad := false, 0
	seen := map[string]int{}
	for _, q := range t.Questions {
		source := root
		if q.name != nil {
			source = named(root, q.name)
		}
		for _, set := range walk(source, q.List, t.Decode) {
			items, ok := set.([]any)
			found = found || ok
			for _, item := range items {
				get := func(path string) any { return first(item, path, t.Decode) }
				f := Field{Label: text(get(q.Label)), Required: get(q.Required) == true}
				if l, ok := q.Labels[text(get(q.ID))]; ok {
					f.Label = l
				}
				if get(q.Hidden) == true || slices.ContainsFunc(t.SkipLabels, func(l string) bool { return strings.EqualFold(l, f.Label) }) {
					continue
				}
				if f.Label == "" {
					bad++
					continue
				}
				choices, _ := get(q.Options).([]any)
				for _, o := range choices {
					if s := text(first(o, q.OptionLabel, t.Decode)); s != "" {
						f.Options = append(f.Options, s)
					}
				}
				if f.Kind = t.kind(text(get(q.Type)), len(f.Options) > 0); f.Kind == kindSkip {
					continue
				}
				if f.ID = text(get(q.ID)); f.ID == "" {
					f.ID = f.Label
				}
				if seen[f.ID]++; seen[f.ID] > 1 {
					f.ID = fmt.Sprintf("%s#%d", f.ID, seen[f.ID])
				}
				fields = append(fields, f)
			}
		}
	}
	return fields, found && (len(fields) > 0 || bad == 0)
}

func (t *Template) kind(systemType string, hasOptions bool) string {
	if k, ok := t.Kinds[systemType]; ok {
		return k
	}
	if hasOptions {
		return KindChoice
	}
	return KindShortText
}
