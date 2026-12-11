package answer

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

type FillOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

type FillField struct {
	Key      string       `json:"key"`
	Label    string       `json:"label"`
	Kind     string       `json:"kind"`
	Required bool         `json:"required"`
	Format   string       `json:"format,omitempty"`
	Options  []FillOption `json:"options"`
	Value    string       `json:"value,omitempty"`
	Values   []string     `json:"values,omitempty"`
}

type FillRequest struct {
	URL     string      `json:"url"`
	Posting string      `json:"posting,omitempty"`
	Title   string      `json:"title"`
	Heading string      `json:"heading,omitempty"`
	Text    string      `json:"text"`
	Fields  []FillField `json:"fields"`
}

type FillVacancy struct {
	ID      int64  `json:"id"`
	Title   string `json:"title"`
	Company string `json:"company"`
	List    string `json:"list"`
	Profile int64  `json:"profile,omitempty"`
}

type FillAnswer struct {
	Key              string   `json:"key"`
	Value            string   `json:"value,omitempty"`
	Values           []string `json:"values,omitempty"`
	Source           string   `json:"source"`
	Note             string   `json:"note"`
	Confirm          bool     `json:"confirm,omitempty"`
	ExtensionKey     string   `json:"extensionKey,omitempty"`
	ExtensionOptions []string `json:"extensionOptions,omitempty"`
}

type FillLeft struct {
	Key    string `json:"key"`
	Reason string `json:"reason"`
	Role   string `json:"role,omitempty"`
}

type FillResponse struct {
	Form    int64        `json:"form"`
	Vacancy *FillVacancy `json:"vacancy"`
	Answers []FillAnswer `json:"answers"`
	Left    []FillLeft   `json:"left"`
	Linked  bool         `json:"linked,omitempty"`
}

func Apply(ctx context.Context, database *db.DB, a Answerer, v Vacancy, vacancy int64, f formread.Form) (int, []formread.Field, error) {
	have := Answers{}
	for _, fl := range f.Fields {
		h := Answer{Values: fl.Values, Source: Source(fl.Source), Note: fl.Note, Basis: fl.Basis}
		if kept(h) {
			have[fl.ID] = h
		}
	}
	if c, ok := a.(Coded); ok && c.Rest != nil && vacancy > 0 {
		c.Rest = nil
		early, err := c.Answer(ctx, v, f, have)
		if err != nil {
			return 0, nil, err
		}
		_, rows := answerRows(f, early)
		rows = slices.DeleteFunc(rows, func(r formread.Field) bool { return len(r.Values) == 0 && r.Note == noteNoAnswerYet })
		if err := saveRows(ctx, database, vacancy, rows); err != nil {
			return 0, nil, err
		}
	}
	got, askErr := a.Answer(ctx, v, f, have)
	if got == nil && askErr != nil {
		return 0, nil, askErr
	}
	answered, out := answerRows(f, got)
	if err := saveRows(ctx, database, vacancy, out); err != nil {
		return answered, out, err
	}
	return answered, out, askErr
}

func answerRows(f formread.Form, got Answers) (int, []formread.Field) {
	answered, out := 0, make([]formread.Field, len(f.Fields))
	for i, fl := range f.Fields {
		g := got[fl.ID]
		if len(g.Values) > 0 {
			answered++
		}
		out[i] = formread.Field{ID: fl.ID, Values: g.Values, Source: string(g.Source), Note: g.Note, Basis: g.Basis, ExtensionKey: g.ExtensionKey, ExtensionOptions: g.ExtensionOptions}
	}
	return answered, out
}

func saveRows(ctx context.Context, database *db.DB, vacancy int64, rows []formread.Field) error {
	if vacancy <= 0 {
		return nil
	}
	return formread.SaveAnswers(ctx, database, server.Account(ctx), vacancy, slices.DeleteFunc(slices.Clone(rows), func(r formread.Field) bool { return r.ExtensionKey != "" }))
}

type Shortlist func(ctx context.Context) ([]locate.Vacancy, error)

func RegisterExtensionRoutes(mux *http.ServeMux, logger *slog.Logger, database *db.DB, cat locate.Catalogue, a Answerer, finder locate.Finder, holding func(context.Context, int64) (string, int64, bool, error), shortlisted Shortlist, enqueue func(runner.Spec) (int64, error)) {
	server.Handle(mux, "POST /api/extension/fill", logger, func(r *http.Request, req FillRequest) (FillResponse, error) {
		return fill(r.Context(), database, cat, a, finder, holding, shortlisted, enqueue, req)
	})
}

func matchByTitle(ctx context.Context, database *db.DB, cat locate.Catalogue, finder locate.Finder, holding func(context.Context, int64) (string, int64, bool, error), shortlisted Shortlist, page string, req FillRequest) (locate.Vacancy, string, int64, error) {
	candidates, err := shortlisted(ctx)
	if err != nil {
		return locate.Vacancy{}, "", 0, err
	}
	v, err := finder.Match(ctx, database, cat, locate.Opened{URL: page, Title: req.Title, Heading: req.Heading, Text: req.Text}, candidates)
	if err != nil || v.ID == 0 {
		return locate.Vacancy{}, "", 0, err
	}
	list, profile, ok, err := holding(ctx, v.ID)
	if err != nil || !ok {
		return locate.Vacancy{}, "", 0, err
	}
	return v, list, profile, nil
}

func fill(ctx context.Context, database *db.DB, cat locate.Catalogue, a Answerer, finder locate.Finder, holding func(context.Context, int64) (string, int64, bool, error), shortlisted Shortlist, enqueue func(runner.Spec) (int64, error), req FillRequest) (FillResponse, error) {
	page, err := finder.Boards.Canonical(req.URL)
	if err != nil || len(req.Fields) == 0 {
		return FillResponse{}, apperr.Invalid{Message: "The page has no address or no form fields."}
	}
	candidates, err := locate.FindVacancy(ctx, database, cat, finder.Boards.Canonical, finder.Boards.Posting, page, req.Posting)
	if err != nil {
		return FillResponse{}, err
	}
	var subject locate.Vacancy
	var list string
	var profile int64
	for _, c := range candidates {
		l, p, ok, err := holding(ctx, c.ID)
		if err != nil {
			return FillResponse{}, err
		}
		if ok {
			subject, list, profile = c, l, p
			break
		}
	}
	linked := false
	if subject.ID == 0 {
		if subject, list, profile, err = matchByTitle(ctx, database, cat, finder, holding, shortlisted, page, req); err != nil {
			return FillResponse{}, err
		}
		linked = subject.ID > 0
	}
	fields := make([]formread.Field, len(req.Fields))
	for i, pf := range req.Fields {
		options := make([]string, len(pf.Options))
		for j, o := range pf.Options {
			options[j] = o.Label
		}
		fields[i] = formread.Field{ID: pf.Key, Label: pf.Label, Kind: cmp.Or(pf.Kind, formread.KindShortText), Required: pf.Required, Options: options}
	}
	vac := Vacancy{ID: subject.ID, Title: subject.Title, Company: subject.Company}
	if subject.ID > 0 {
		if fields, err = formread.Merge(ctx, database, server.Account(ctx), subject.ID, page, fields, time.Now()); err != nil {
			return FillResponse{}, err
		}
	} else {
		vac = Vacancy{Title: req.Title, Text: req.Text}
	}
	_, answers, err := Apply(ctx, database, a, vac, subject.ID, formread.Form{URL: page, Fields: fields})
	if err != nil {
		return FillResponse{}, err
	}
	stored := map[string]formread.Field{}
	if subject.ID > 0 {
		saved, _, err := formread.Load(ctx, database, server.Account(ctx), subject.ID)
		if err != nil {
			return FillResponse{}, err
		}
		for _, f := range saved.Fields {
			stored[f.ID] = f
		}
	}
	for i := range answers {
		answers[i].Kind, answers[i].Ready = fields[i].Kind, stored[answers[i].ID].Ready
		answers[i].ID = req.Fields[i].Key
	}
	out := reply(subject, list, profile, answers)
	if linked {
		out.Linked = true
		if _, err := finder.Link(ctx, database, cat, subject.ID, page, time.Now()); err != nil && !errors.Is(err, locate.ErrUnreadable) && !errors.Is(err, locate.ErrMismatch) {
			return FillResponse{}, err
		}
		if _, err := enqueue(runner.Spec{Kind: formread.AnswerKind, Subject: runner.JobSubject(server.Account(ctx), subject.ID)}); err != nil && !errors.As(err, new(apperr.Forbidden)) {
			return FillResponse{}, err
		}
	}
	return out, nil
}

func reply(subject locate.Vacancy, list string, profile int64, fields []formread.Field) FillResponse {
	out := FillResponse{Form: subject.ID, Answers: []FillAnswer{}, Left: []FillLeft{}}
	if subject.ID > 0 {
		out.Vacancy = &FillVacancy{ID: subject.ID, Title: subject.Title, Company: subject.Company, List: list, Profile: profile}
	}
	for _, fl := range fields {
		if fl.ExtensionKey != "" {
			out.Answers = append(out.Answers, FillAnswer{Key: fl.ID, Source: fl.Source, Note: fl.Note, ExtensionKey: fl.ExtensionKey, ExtensionOptions: fl.ExtensionOptions})
			continue
		}
		if len(fl.Values) == 0 {
			out.Left = append(out.Left, FillLeft{Key: fl.ID, Reason: cmp.Or(fl.Note, noteNoAnswerYet), Role: map[string]string{noteConsent: "consent", noteCV: "cv"}[fl.Note]})
			continue
		}
		out.Answers = append(out.Answers, FillAnswer{Key: fl.ID, Value: fl.Values[0], Values: fl.Values, Source: fl.Source, Note: fl.Note, Confirm: ToConfirm(fl)})
	}
	return out
}
