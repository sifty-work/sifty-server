package application

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

type fieldEdit struct {
	Values   []string `json:"values"`
	Revision int64    `json:"revision"`
}

type emailEdit struct {
	Address string `json:"address"`
}

func keepEmail(ctx context.Context, database *db.DB, cat Catalogue, now func() time.Time, vacancy int64, address string) error {
	stored, have, err := formread.Load(ctx, database, server.Account(ctx), vacancy)
	if err != nil {
		return err
	}
	if have && stored.System != formread.SystemEmail && stored.State != formread.StateUnsupported && stored.State != formread.StateUnreadable {
		return apperr.Conflict{Message: "This role has an application form."}
	}
	return locate.SetEmail(ctx, database, cat, vacancy, strings.TrimSpace(address), now())
}

type pageEdit struct {
	Address string `json:"address"`
}

func linkPage(ctx context.Context, database *db.DB, profiles Profiles, cat Catalogue, finder locate.Finder, now time.Time, vacancy int64, address string) error {
	if _, _, held, err := profiles.Holding(ctx, vacancy); err != nil || !held {
		if err == nil {
			err = apperr.NotFound{Message: "Role not found."}
		}
		return err
	}
	if page, _, err := locate.Page(ctx, database, vacancy); err != nil || page != "" {
		if err == nil {
			err = apperr.Invalid{Message: "This role already has an employer page."}
		}
		return err
	}
	v, err := finder.Link(ctx, database, cat, vacancy, strings.TrimSpace(address), now)
	switch {
	case errors.Is(err, locate.ErrUnreadable):
		return apperr.Invalid{Message: "Sifty cannot open this address."}
	case errors.Is(err, locate.ErrMismatch):
		return apperr.Invalid{Message: "This page is not the page of " + v.Title + " at " + v.Company + "."}
	}
	return err
}

type versionPick struct {
	Version  int   `json:"version"`
	Revision int64 `json:"revision"`
}

type readyMark struct {
	Ready    bool  `json:"ready"`
	Revision int64 `json:"revision"`
}

type reviseBody struct {
	Message    string   `json:"message"`
	Asked      string   `json:"asked"`
	AskedAbout string   `json:"askedAbout"`
	Values     []string `json:"values"`
	Revision   int64    `json:"revision"`
}

type reviseView struct {
	Field    formread.Field `json:"field"`
	Note     string         `json:"note"`
	Question string         `json:"question"`
	Facts    []SaidItem     `json:"facts"`
}

const reviseFailure = "The model could not answer. Try again."

const reviseNothing = "The model changed nothing. Try again."

func refused(logger *slog.Logger, what string, vacancy int64, fallback string, err error) error {
	var explained runner.Explained
	var forbidden apperr.Forbidden
	if errors.As(err, &forbidden) {
		return forbidden
	}
	if errors.As(err, &explained) {
		return apperr.Invalid{Message: explained.Sentence()}
	}
	logger.Warn(what+" failed", "vacancy", vacancy, "err", err)
	return apperr.Invalid{Message: fallback}
}

type pasteBody struct {
	Text string `json:"text"`
}

const pasteFailure = "The model could not read the form. Try again."

func findQuestions(ctx context.Context, logger *slog.Logger, source func(kind, class string, vacancy ...int64) models.Model, vacancy int64, body pasteBody) ([]formread.Field, error) {
	if strings.TrimSpace(body.Text) == "" {
		return nil, apperr.Invalid{Message: "Paste the text of the form."}
	}
	model := func() models.Model { return source(models.NamedTask("extract_questions").Work, "user", vacancy) }
	found, err := answer.Questioner{Model: model}.Find(ctx, body.Text)
	if err != nil {
		return nil, refused(logger, "pasted form", vacancy, pasteFailure, err)
	}
	return found, nil
}

func storeQuestions(ctx context.Context, database *db.DB, profiles Profiles, cat Catalogue, enqueue func(runner.Spec) (int64, error), now func() time.Time, vacancy int64, body []formread.Field) (formread.ApplicationView, error) {
	fields, err := formread.Pasted(body)
	if err == nil {
		err = formread.Pasteable(ctx, database, server.Account(ctx), vacancy)
	}
	if err != nil {
		return formread.ApplicationView{}, err
	}
	answer.ClassifyPasted(fields)
	pages, err := locate.Addresses(ctx, database, cat, vacancy)
	if err != nil {
		return formread.ApplicationView{}, err
	}
	if _, err := formread.Merge(ctx, database, server.Account(ctx), vacancy, append(pages, "")[0], fields, now()); err != nil {
		return formread.ApplicationView{}, err
	}
	if _, err := enqueue(runner.Spec{Kind: formread.AnswerKind, Subject: runner.JobSubject(server.Account(ctx), vacancy)}); err != nil {
		return formread.ApplicationView{}, err
	}
	return view(ctx, database, profiles, cat, vacancy)
}

func queueRetry(ctx context.Context, database *db.DB, enqueue func(runner.Spec) (int64, error), vacancy int64) error {
	stored, _, err := formread.Load(ctx, database, server.Account(ctx), vacancy)
	if err != nil {
		return err
	}
	_, err = enqueue(runner.Spec{Kind: formread.JobKind(stored), Subject: runner.JobSubject(server.Account(ctx), vacancy)})
	return err
}

func refuseSensitiveField(ctx context.Context, database *db.DB, account, vacancy int64, fieldKey string) error {
	stored, have, err := formread.Load(ctx, database, account, vacancy)
	if err != nil || !have {
		return err
	}
	for _, f := range stored.Fields {
		if f.ID == fieldKey {
			k := answer.KeyOf(f.Label, f.Kind, f.Options)
			if answer.IsSensitiveKey(k) {
				return apperr.Invalid{Message: "Answers to this question are kept in the Sifty extension only."}
			}
			break
		}
	}
	return nil
}

func revise(ctx context.Context, database *db.DB, profiles Profiles, cat Catalogue, source func(kind, class string, vacancy ...int64) models.Model, now func() time.Time, logger *slog.Logger, vacancy int64, key string, body reviseBody) (reviseView, error) {
	a, err := load(ctx, database, profiles, cat, vacancy)
	if err == nil && len(a.form) == 0 {
		err = apperr.NotFound{Message: "This role has no application form yet."}
	}
	if err != nil {
		return reviseView{}, err
	}
	i := slices.IndexFunc(a.view.Fields, func(f formread.Field) bool { return f.ID == key })
	if i < 0 {
		return reviseView{}, apperr.NotFound{Message: "This question is not in the form."}
	}
	field := a.view.Fields[i]
	if k := answer.KeyOf(field.Label, field.Kind, field.Options); answer.IsSensitiveKey(k) {
		return reviseView{}, apperr.Invalid{Message: "Answers to this question are kept in the Sifty extension only."}
	}
	text := strings.TrimSpace(body.Message)
	switch {
	case text == "":
		return reviseView{}, apperr.Invalid{Message: "The message is empty."}
	case field.Revision != body.Revision:
		return reviseView{}, formread.ErrChangedElsewhere
	}
	subject, err := vacancyForAnswers(ctx, database, cat, vacancy)
	if err != nil {
		return reviseView{}, err
	}
	reviser := answer.Reviser{Model: source(models.NamedTask("rewrite_answer").Work, "user", vacancy)}
	revision, err := reviser.Revise(ctx, subject, a.known, field, body.Values, body.Asked, body.AskedAbout, text)
	if err != nil {
		return reviseView{}, refused(logger, "answer revise", vacancy, reviseFailure, err)
	}
	if len(revision.Values) == 0 && revision.Question == "" && len(revision.Facts) == 0 && revision.Note == "" {
		return reviseView{}, apperr.Invalid{Message: reviseNothing}
	}
	written := len(revision.Values) > 0 && !slices.Equal(revision.Values, field.Values)
	if written {
		if err := formread.Edit(ctx, database, server.Account(ctx), vacancy, key, revision.Values, body.Revision, formread.SourceDrafted, revision.Basis); err != nil {
			return reviseView{}, err
		}
	}
	out := reviseView{Field: field, Note: revision.Note, Question: revision.Question, Facts: []SaidItem{}}
	for _, fact := range revision.Facts {
		saved, err := profiles.SaveSaid(ctx, fact, a.company, vacancy, field.Label, now())
		if err != nil {
			return reviseView{}, err
		}
		out.Facts = append(out.Facts, saved)
	}
	if written {
		stored, err := load(ctx, database, profiles, cat, vacancy)
		if err != nil {
			return reviseView{}, err
		}
		if i := slices.IndexFunc(stored.view.Fields, func(f formread.Field) bool { return f.ID == key }); i >= 0 {
			out.Field = stored.view.Fields[i]
		}
	}
	return out, nil
}

func kept(ctx context.Context, database *db.DB, profiles Profiles, cat Catalogue, now func() time.Time, vacancy int64, key string, values []string) (formread.ApplicationView, error) {
	a, err := load(ctx, database, profiles, cat, vacancy)
	if err != nil || a.view.System == formread.SystemEmail {
		return a.view, err
	}
	if i := slices.IndexFunc(a.view.Fields, func(f formread.Field) bool { return f.ID == key }); i >= 0 {
		if err := profiles.SaveQA(ctx, a.view.Fields[i].Label, strings.Join(values, ", "), a.company, vacancy, now()); err != nil {
			return formread.ApplicationView{}, err
		}
	}
	return a.view, nil
}

func onVacancy[Req, Resp any](cat Catalogue, do func(*http.Request, int64, Req) (Resp, error)) func(*http.Request, Req) (Resp, error) {
	return func(r *http.Request, body Req) (Resp, error) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			return *new(Resp), apperr.NotFound{Message: "Role not found."}
		}
		vacancy, err := cat.ResolveVacancy(r.Context(), id)
		if err != nil {
			return *new(Resp), err
		}
		return do(r, vacancy, body)
	}
}

func RegisterRoutes(mux *http.ServeMux, logger *slog.Logger, database *db.DB, enqueue func(runner.Spec) (int64, error), source func(kind, class string, vacancy ...int64) models.Model, profiles Profiles, cat Catalogue, lists Lists, finder locate.Finder, now func() time.Time) {
	server.Handle(mux, "GET /api/vacancies/{id}/application", logger, onVacancy(cat, func(r *http.Request, vacancy int64, _ struct{}) (formread.ApplicationView, error) {
		account := server.Account(r.Context())
		stale, err := stale(r.Context(), database, lists, account, vacancy, now())
		if err == nil && stale {
			_, err = enqueue(runner.Spec{Kind: formread.Kind, Subject: runner.JobSubject(account, vacancy), Params: json.RawMessage(formread.Recheck)})
		}
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return view(r.Context(), database, profiles, cat, vacancy)
	}))
	server.Handle(mux, "PATCH /api/vacancies/{id}/application/fields/{field}", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body fieldEdit) (formread.ApplicationView, error) {
		if err := refuseSensitiveField(r.Context(), database, server.Account(r.Context()), vacancy, r.PathValue("field")); err != nil {
			return formread.ApplicationView{}, err
		}
		if err := formread.Edit(r.Context(), database, server.Account(r.Context()), vacancy, r.PathValue("field"), body.Values, body.Revision, formread.SourceUser, formread.Basis{}); err != nil {
			return formread.ApplicationView{}, err
		}
		return kept(r.Context(), database, profiles, cat, now, vacancy, r.PathValue("field"), body.Values)
	}))
	server.Handle(mux, "DELETE /api/vacancies/{id}/application/fields/{field}", logger, onVacancy(cat, func(r *http.Request, vacancy int64, _ struct{}) (formread.ApplicationView, error) {
		if err := formread.Remove(r.Context(), database, server.Account(r.Context()), vacancy, r.PathValue("field")); err != nil {
			return formread.ApplicationView{}, err
		}
		return view(r.Context(), database, profiles, cat, vacancy)
	}))
	server.Handle(mux, "PUT /api/vacancies/{id}/application/email", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body emailEdit) (formread.ApplicationView, error) {
		err := keepEmail(r.Context(), database, cat, now, vacancy, body.Address)
		if err == nil {
			_, err = enqueue(runner.Spec{Kind: formread.Kind, Subject: runner.JobSubject(server.Account(r.Context()), vacancy)})
		}
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return view(r.Context(), database, profiles, cat, vacancy)
	}))
	server.Handle(mux, "POST /api/vacancies/{id}/application/employer-page", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body pageEdit) (formread.ApplicationView, error) {
		err := linkPage(r.Context(), database, profiles, cat, finder, now(), vacancy, body.Address)
		if err == nil {
			_, err = enqueue(runner.Spec{Kind: formread.Kind, Subject: runner.JobSubject(server.Account(r.Context()), vacancy)})
		}
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return view(r.Context(), database, profiles, cat, vacancy)
	}))
	server.Handle(mux, "POST /api/vacancies/{id}/application/fields/{field}/version", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body versionPick) (formread.ApplicationView, error) {
		picked, err := formread.SwitchVersion(r.Context(), database, server.Account(r.Context()), vacancy, r.PathValue("field"), body.Version, body.Revision)
		if err != nil {
			return formread.ApplicationView{}, err
		}
		if picked.Source != formread.SourceUser {
			return view(r.Context(), database, profiles, cat, vacancy)
		}
		return kept(r.Context(), database, profiles, cat, now, vacancy, r.PathValue("field"), picked.Values)
	}))
	server.Handle(mux, "POST /api/vacancies/{id}/application/fields/{field}/ready", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body readyMark) (formread.ApplicationView, error) {
		if err := formread.SetReady(r.Context(), database, server.Account(r.Context()), vacancy, r.PathValue("field"), body.Ready, body.Revision); err != nil {
			return formread.ApplicationView{}, err
		}
		return view(r.Context(), database, profiles, cat, vacancy)
	}))
	server.Handle(mux, "POST /api/vacancies/{id}/application/fields/{field}/revise", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body reviseBody) (reviseView, error) {
		return revise(r.Context(), database, profiles, cat, source, now, logger, vacancy, r.PathValue("field"), body)
	}))
	server.Handle(mux, "POST /api/vacancies/{id}/application/paste", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body pasteBody) ([]formread.Field, error) {
		if err := formread.Pasteable(r.Context(), database, server.Account(r.Context()), vacancy); err != nil {
			return nil, err
		}
		return findQuestions(r.Context(), logger, source, vacancy, body)
	}))
	server.Handle(mux, "POST /api/vacancies/{id}/application/questions", logger, onVacancy(cat, func(r *http.Request, vacancy int64, body []formread.Field) (formread.ApplicationView, error) {
		return storeQuestions(r.Context(), database, profiles, cat, enqueue, now, vacancy, body)
	}))
	server.Handle(mux, "POST /api/vacancies/{id}/application/retry", logger, onVacancy(cat, func(r *http.Request, vacancy int64, _ struct{}) (formread.ApplicationView, error) {
		if err := queueRetry(r.Context(), database, enqueue, vacancy); err != nil {
			return formread.ApplicationView{}, err
		}
		return view(r.Context(), database, profiles, cat, vacancy)
	}))
}
