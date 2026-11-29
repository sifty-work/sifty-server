package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

func runPrepare(ctx context.Context, j *runner.Job, database *db.DB, reader formread.FormReader, answerer func(vacancy int64) answer.Answerer, now func() time.Time) error {
	vacancy, err := strconv.ParseInt(j.Subject, 10, 64)
	if err != nil {
		return runner.Permanent(err)
	}
	pages, err := formread.Addresses(ctx, database, vacancy)
	if errors.As(err, new(apperr.NotFound)) {
		return nil
	}
	if err != nil {
		return err
	}
	rel, err := j.Lane(ctx, "net")
	if err != nil {
		return err
	}
	defer rel()
	draft := func(form formread.Form) error {
		if err := formread.Save(ctx, database, vacancy, form, formread.StateRead, "", now()); err != nil {
			return err
		}
		return answerStored(ctx, j, database, answerer, vacancy)
	}
	unread := func(form formread.Form, state, reason string) error {
		email, err := locate.Email(ctx, database, vacancy)
		if err != nil {
			return err
		}
		stored, have, err := formread.Load(ctx, database, vacancy)
		if err != nil {
			return err
		}
		if email != "" && !(have && stored.System == formread.SystemPage) {
			return draft(formread.EmailForm())
		}
		return formread.Save(ctx, database, vacancy, form, state, reason, now())
	}
	for _, page := range pages {
		form, err := reader.Read(ctx, page)
		var unreadable formread.Unreadable
		var closed formread.Closed
		switch {
		case errors.Is(err, formread.ErrNoTemplate):
			continue
		case errors.As(err, &closed):
			return formread.Save(ctx, database, vacancy, formread.Form{URL: page, System: closed.System}, formread.StateClosed, "", now())
		case errors.As(err, &unreadable):
			return unread(formread.Form{URL: page, System: unreadable.System}, formread.StateUnreadable, unreadable.Reason)
		case err != nil:
			if errors.Is(err, fetch.ErrOffline) {
				return runner.Permanent(err)
			}
			return err
		}
		return draft(form)
	}
	return unread(formread.Form{}, formread.StateUnsupported, "")
}

func runAnswerStored(ctx context.Context, j *runner.Job, database *db.DB, answerer func(vacancy int64) answer.Answerer) error {
	vacancy, err := strconv.ParseInt(j.Subject, 10, 64)
	if err != nil {
		return runner.Permanent(err)
	}
	rel, err := j.Lane(ctx, "net")
	if err != nil {
		return err
	}
	defer rel()
	stored, have, err := formread.Load(ctx, database, vacancy)
	if err != nil || !have || stored.System != formread.SystemPage || stored.State != formread.StateRead {
		return err
	}
	return answerStored(ctx, j, database, answerer, vacancy)
}

func answerStored(ctx context.Context, j *runner.Job, database *db.DB, answerer func(vacancy int64) answer.Answerer, vacancy int64) error {
	stored, _, err := formread.Load(ctx, database, vacancy)
	if err != nil {
		return err
	}
	subject, err := vacancyForAnswers(ctx, database, vacancy)
	if err != nil {
		return err
	}
	answered, _, err := answer.Apply(ctx, database, answerer(vacancy), subject, vacancy, stored.Form)
	if err == nil {
		j.Progress(answered, len(stored.Fields), fmt.Sprintf("Answered %d of %d field(s)", answered, len(stored.Fields)))
	}
	return err
}

func vacancyForAnswers(ctx context.Context, database *db.DB, id int64) (answer.Vacancy, error) {
	t, err := catalog.New(database, nil).VacancyText(ctx, id)
	if err != nil {
		return answer.Vacancy{}, err
	}
	body, err := catalog.Body(t.Body)
	if err != nil {
		return answer.Vacancy{}, err
	}
	text := listing.PlainText(body)
	stored, err := formread.EmployerText(ctx, database, id)
	if err != nil {
		return answer.Vacancy{}, err
	}
	if employer := listing.PlainText(html.UnescapeString(stored)); len(employer) > len(text) {
		text = employer
	}
	return answer.Vacancy{Title: t.Title, Company: t.Company, Text: text}, nil
}

type application struct {
	view    formread.ApplicationView
	form    []formread.Field
	known   answer.Known
	company string
}

func loadApplication(ctx context.Context, database *db.DB, vacancy int64) (application, error) {
	v, err := formread.ViewOf(ctx, database, vacancy)
	if err == nil {
		v.Email, err = locate.Email(ctx, database, vacancy)
	}
	a := application{view: v, form: v.Fields}
	if err != nil || len(v.Fields) == 0 {
		return a, err
	}
	if a.known, err = (answerData{database}).Known(ctx); err != nil {
		return application{}, err
	}
	subject, err := formread.SubjectOf(ctx, database, vacancy)
	if err != nil {
		return application{}, err
	}
	a.company = subject.Company
	a.view.Fields = slices.DeleteFunc(slices.Clone(v.Fields), func(f formread.Field) bool { return !answer.Open(f, a.known, a.company) })
	answer.Annotate(a.view.Fields)
	return a, nil
}

func applicationView(ctx context.Context, database *db.DB, vacancy int64) (formread.ApplicationView, error) {
	a, err := loadApplication(ctx, database, vacancy)
	return a.view, err
}

func requirePrepared(fields []formread.Field) error {
	if len(fields) == 0 {
		return apperr.NotFound{Message: "This role has no application form yet."}
	}
	return nil
}

func queuePrepare(ctx context.Context, database *db.DB, enqueue func(runner.Spec) (int64, error), subject string) error {
	vacancy, err := strconv.ParseInt(subject, 10, 64)
	if err != nil {
		return err
	}
	if stored, have, err := formread.Load(ctx, database, vacancy); err != nil || (have && stored.State != formread.StateUnsupported) {
		return err
	}
	_, err = enqueue(runner.Spec{Kind: formread.Kind, Subject: subject})
	return err
}

type fieldEdit struct {
	Values   []string `json:"values"`
	Revision int64    `json:"revision"`
}

type emailEdit struct {
	Address string `json:"address"`
}

func keepEmail(ctx context.Context, database *db.DB, now func() time.Time, vacancy int64, address string) error {
	stored, have, err := formread.Load(ctx, database, vacancy)
	if err != nil {
		return err
	}
	if have && stored.System != formread.SystemEmail && stored.State != formread.StateUnsupported && stored.State != formread.StateUnreadable {
		return apperr.Conflict{Message: "This role has an application form."}
	}
	return locate.SetEmail(ctx, database, vacancy, strings.TrimSpace(address), now())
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
	Message  string   `json:"message"`
	Asked    string   `json:"asked"`
	Values   []string `json:"values"`
	Revision int64    `json:"revision"`
}

type reviseView struct {
	Field    formread.Field       `json:"field"`
	Note     string               `json:"note"`
	Question string               `json:"question"`
	Facts    []candidate.SaidItem `json:"facts"`
}

const reviseFailure = "The model could not answer. Try again."

const reviseNothing = "The model changed nothing. Try again."

func refused(logger *slog.Logger, what string, vacancy int64, fallback string, err error) error {
	var explained runner.Explained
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

func findQuestions(ctx context.Context, logger *slog.Logger, source modelSource, vacancy int64, body pasteBody) ([]formread.Field, error) {
	if strings.TrimSpace(body.Text) == "" {
		return nil, apperr.Invalid{Message: "Paste the text of the form."}
	}
	model := func() models.Model { return source.For(models.NamedTask("extract_questions").Work, "user", vacancy) }
	found, err := answer.Questioner{Model: model}.Find(ctx, body.Text)
	if err != nil {
		return nil, refused(logger, "pasted form", vacancy, pasteFailure, err)
	}
	return found, nil
}

func storeQuestions(ctx context.Context, database *db.DB, enqueue func(runner.Spec) (int64, error), now func() time.Time, vacancy int64, body []formread.Field) (formread.ApplicationView, error) {
	fields, err := formread.Pasted(body)
	if err != nil {
		return formread.ApplicationView{}, err
	}
	pages, err := formread.Addresses(ctx, database, vacancy)
	if err != nil {
		return formread.ApplicationView{}, err
	}
	if _, err := formread.Merge(ctx, database, vacancy, append(pages, "")[0], fields, now()); err != nil {
		return formread.ApplicationView{}, err
	}
	if _, err := enqueue(runner.Spec{Kind: formread.AnswerKind, Subject: strconv.FormatInt(vacancy, 10)}); err != nil {
		return formread.ApplicationView{}, err
	}
	return applicationView(ctx, database, vacancy)
}

func queueRetry(ctx context.Context, database *db.DB, enqueue func(runner.Spec) (int64, error), vacancy int64) error {
	kind := formread.Kind
	stored, have, err := formread.Load(ctx, database, vacancy)
	if err != nil {
		return err
	}
	if have && stored.System == formread.SystemPage && stored.State == formread.StateRead {
		kind = formread.AnswerKind
	}
	_, err = enqueue(runner.Spec{Kind: kind, Subject: strconv.FormatInt(vacancy, 10)})
	return err
}

func revise(ctx context.Context, database *db.DB, source modelSource, now func() time.Time, logger *slog.Logger, vacancy int64, key string, body reviseBody) (reviseView, error) {
	a, err := loadApplication(ctx, database, vacancy)
	if err == nil {
		err = requirePrepared(a.form)
	}
	if err != nil {
		return reviseView{}, err
	}
	i := slices.IndexFunc(a.view.Fields, func(f formread.Field) bool { return f.ID == key })
	if i < 0 {
		return reviseView{}, apperr.NotFound{Message: "This question is not in the form."}
	}
	field := a.view.Fields[i]
	text := strings.TrimSpace(body.Message)
	switch {
	case text == "":
		return reviseView{}, apperr.Invalid{Message: "The message is empty."}
	case field.Revision != body.Revision:
		return reviseView{}, formread.ErrChangedElsewhere
	}
	subject, err := vacancyForAnswers(ctx, database, vacancy)
	if err != nil {
		return reviseView{}, err
	}
	reviser := answer.Reviser{Model: source.For(models.NamedTask("rewrite_answer").Work, "user", vacancy)}
	revision, err := reviser.Revise(ctx, subject, a.known, field, body.Values, body.Asked, text)
	if err != nil {
		return reviseView{}, refused(logger, "answer revise", vacancy, reviseFailure, err)
	}
	if len(revision.Values) == 0 && revision.Question == "" && len(revision.Facts) == 0 {
		return reviseView{}, apperr.Invalid{Message: reviseNothing}
	}
	if len(revision.Values) > 0 {
		if err := formread.Edit(ctx, database, vacancy, key, revision.Values, body.Revision, formread.SourceDrafted, revision.Basis); err != nil {
			return reviseView{}, err
		}
	}
	out := reviseView{Field: field, Note: revision.Note, Question: revision.Question, Facts: []candidate.SaidItem{}}
	for _, fact := range revision.Facts {
		saved, err := candidate.SaveSaid(ctx, database, fact, a.company, vacancy, field.Label, now())
		if err != nil {
			return reviseView{}, err
		}
		out.Facts = append(out.Facts, saved)
	}
	if len(revision.Values) > 0 {
		stored, err := loadApplication(ctx, database, vacancy)
		if err != nil {
			return reviseView{}, err
		}
		if i := slices.IndexFunc(stored.view.Fields, func(f formread.Field) bool { return f.ID == key }); i >= 0 {
			out.Field = stored.view.Fields[i]
		}
	}
	return out, nil
}

func keptApplication(ctx context.Context, database *db.DB, now func() time.Time, vacancy int64, key string, values []string) (formread.ApplicationView, error) {
	a, err := loadApplication(ctx, database, vacancy)
	if err != nil || a.view.System == formread.SystemEmail {
		return a.view, err
	}
	if i := slices.IndexFunc(a.view.Fields, func(f formread.Field) bool { return f.ID == key }); i >= 0 {
		if err := candidate.SaveQA(ctx, database, a.view.Fields[i].Label, strings.Join(values, ", "), a.company, vacancy, now()); err != nil {
			return formread.ApplicationView{}, err
		}
	}
	return a.view, nil
}

func registerApplicationRoutes(mux *http.ServeMux, logger *slog.Logger, database *db.DB, enqueue func(runner.Spec) (int64, error), source modelSource, now func() time.Time) {
	vacancyOf := func(r *http.Request) (int64, error) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		if err != nil {
			return 0, apperr.NotFound{Message: "Role not found."}
		}
		return inbox.ResolveVacancy(r.Context(), database, id)
	}
	server.Handle(mux, "GET /api/vacancies/{id}/application", logger, func(r *http.Request, _ struct{}) (formread.ApplicationView, error) {
		vacancy, err := vacancyOf(r)
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return applicationView(r.Context(), database, vacancy)
	})
	server.Handle(mux, "PATCH /api/vacancies/{id}/application/fields/{field}", logger, func(r *http.Request, body fieldEdit) (formread.ApplicationView, error) {
		vacancy, err := vacancyOf(r)
		if err == nil {
			err = formread.Edit(r.Context(), database, vacancy, r.PathValue("field"), body.Values, body.Revision, formread.SourceUser, formread.Basis{})
		}
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return keptApplication(r.Context(), database, now, vacancy, r.PathValue("field"), body.Values)
	})
	server.Handle(mux, "PUT /api/vacancies/{id}/application/email", logger, func(r *http.Request, body emailEdit) (formread.ApplicationView, error) {
		vacancy, err := vacancyOf(r)
		if err == nil {
			err = keepEmail(r.Context(), database, now, vacancy, body.Address)
		}
		if err == nil {
			_, err = enqueue(runner.Spec{Kind: formread.Kind, Subject: strconv.FormatInt(vacancy, 10)})
		}
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return applicationView(r.Context(), database, vacancy)
	})
	server.Handle(mux, "POST /api/vacancies/{id}/application/fields/{field}/version", logger, func(r *http.Request, body versionPick) (formread.ApplicationView, error) {
		vacancy, err := vacancyOf(r)
		if err != nil {
			return formread.ApplicationView{}, err
		}
		picked, err := formread.SwitchVersion(r.Context(), database, vacancy, r.PathValue("field"), body.Version, body.Revision)
		if err != nil {
			return formread.ApplicationView{}, err
		}
		if picked.Source != formread.SourceUser {
			return applicationView(r.Context(), database, vacancy)
		}
		return keptApplication(r.Context(), database, now, vacancy, r.PathValue("field"), picked.Values)
	})
	server.Handle(mux, "POST /api/vacancies/{id}/application/fields/{field}/ready", logger, func(r *http.Request, body readyMark) (formread.ApplicationView, error) {
		vacancy, err := vacancyOf(r)
		if err == nil {
			err = formread.SetReady(r.Context(), database, vacancy, r.PathValue("field"), body.Ready, body.Revision)
		}
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return applicationView(r.Context(), database, vacancy)
	})
	server.Handle(mux, "POST /api/vacancies/{id}/application/fields/{field}/revise", logger, func(r *http.Request, body reviseBody) (reviseView, error) {
		vacancy, err := vacancyOf(r)
		if err != nil {
			return reviseView{}, err
		}
		return revise(r.Context(), database, source, now, logger, vacancy, r.PathValue("field"), body)
	})
	server.Handle(mux, "POST /api/vacancies/{id}/application/paste", logger, func(r *http.Request, body pasteBody) ([]formread.Field, error) {
		vacancy, err := vacancyOf(r)
		if err != nil {
			return nil, err
		}
		return findQuestions(r.Context(), logger, source, vacancy, body)
	})
	server.Handle(mux, "POST /api/vacancies/{id}/application/questions", logger, func(r *http.Request, body []formread.Field) (formread.ApplicationView, error) {
		vacancy, err := vacancyOf(r)
		if err != nil {
			return formread.ApplicationView{}, err
		}
		return storeQuestions(r.Context(), database, enqueue, now, vacancy, body)
	})
	server.Handle(mux, "POST /api/vacancies/{id}/application/retry", logger, func(r *http.Request, _ struct{}) (formread.ApplicationView, error) {
		vacancy, err := vacancyOf(r)
		if err != nil {
			return formread.ApplicationView{}, err
		}
		if err := queueRetry(r.Context(), database, enqueue, vacancy); err != nil {
			return formread.ApplicationView{}, err
		}
		return applicationView(r.Context(), database, vacancy)
	})
}
