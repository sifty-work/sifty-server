package application

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"slices"
	"time"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

type SaidItem struct {
	ID        int64  `json:"id"`
	Text      string `json:"text"`
	State     string `json:"state"`
	Company   string `json:"company"`
	Title     string `json:"title"`
	Question  string `json:"question"`
	CreatedAt string `json:"createdAt"`
	Statement string `json:"statement"`
	Topic     string `json:"topic"`
}

type Profiles interface {
	answer.Data
	Holding(ctx context.Context, id int64) (list string, profile int64, held bool, err error)
	SaveQA(ctx context.Context, question, answer, company string, vacancy int64, at time.Time) error
	SaveSaid(ctx context.Context, fact, company string, vacancy int64, question string, at time.Time) (SaidItem, error)
}

type Lists interface {
	ShortlistingAccounts(ctx context.Context, vacancy int64) ([]int64, error)
	HasConfirmedApplication(ctx context.Context, account, vacancy int64) (bool, error)
}

type Catalogue interface {
	locate.Catalogue
	ResolveVacancy(ctx context.Context, id int64) (int64, error)
	VacancyText(ctx context.Context, id int64) (answer.Vacancy, error)
	Company(ctx context.Context, id int64) (string, error)
	PlainText(html string) string
}

func EmailForm() formread.Form {
	return formread.Form{System: formread.SystemEmail, Fields: []formread.Field{
		{ID: formread.EmailSubject, Label: "E-mail subject", Kind: formread.KindShortText, Required: true},
		{ID: formread.EmailLetter, Label: "E-mail cover letter", Kind: formread.KindLongText, Required: true},
	}}
}

func vacancyForAnswers(ctx context.Context, database *db.DB, cat Catalogue, id int64) (answer.Vacancy, error) {
	v, err := cat.VacancyText(ctx, id)
	if err != nil {
		return answer.Vacancy{}, err
	}
	v.ID = id
	stored, err := formread.EmployerText(ctx, database, server.Account(ctx), id)
	if err != nil {
		return answer.Vacancy{}, err
	}
	if employer := cat.PlainText(html.UnescapeString(stored)); len(employer) > len(v.Text) {
		v.Text = employer
	}
	return v, nil
}

type loaded struct {
	view    formread.ApplicationView
	form    []formread.Field
	known   answer.Known
	company string
}

func load(ctx context.Context, database *db.DB, profiles Profiles, cat Catalogue, vacancy int64) (loaded, error) {
	state, _, err := runner.Latest(ctx, database, locate.Kind, runner.JobSubject(server.Account(ctx), vacancy))
	if err != nil {
		return loaded{}, err
	}
	v, err := formread.ViewOf(ctx, database, server.Account(ctx), vacancy, state == "queued" || state == "running")
	if err == nil {
		v.Email, err = locate.Email(ctx, database, vacancy)
	}
	if err == nil {
		var page string
		page, _, err = locate.Page(ctx, database, vacancy)
		v.AddPage = page == ""
	}
	a := loaded{view: v, form: v.Fields}
	if err != nil || len(v.Fields) == 0 {
		return a, err
	}
	if a.known, err = profiles.Known(ctx); err != nil {
		return loaded{}, err
	}
	if a.company, err = cat.Company(ctx, vacancy); err != nil {
		return loaded{}, err
	}
	idle := !slices.Contains([]string{"answering", "reading", "checking"}, v.State)
	if a.view.Fields, err = answer.Rows(ctx, profiles, answer.Vacancy{ID: vacancy, Company: a.company}, v.Fields, a.known, idle); err != nil {
		return loaded{}, err
	}
	answer.Annotate(a.view.Fields)
	return a, nil
}

func view(ctx context.Context, database *db.DB, profiles Profiles, cat Catalogue, vacancy int64) (formread.ApplicationView, error) {
	a, err := load(ctx, database, profiles, cat, vacancy)
	return a.view, err
}

func Prepare(ctx context.Context, j *runner.Job, database *db.DB, cat Catalogue, reader formread.FormReader, answerer func(vacancy int64) answer.Answerer, now func() time.Time) error {
	account, vacancy, err := runner.ParseJobSubject(j.Subject)
	if err != nil {
		return runner.Permanent(err)
	}
	pages, err := locate.Addresses(ctx, database, cat, vacancy)
	if errors.As(err, new(apperr.NotFound)) {
		return nil
	}
	if err != nil {
		return err
	}
	stored, have, err := formread.Load(ctx, database, account, vacancy)
	if err != nil {
		return err
	}
	rel, err := j.Lane(ctx, "net")
	if err != nil {
		return err
	}
	defer rel()
	draft := func(form formread.Form) error {
		if stored.FromSite() && len(form.Fields) == 0 {
			return formread.Unchecked(ctx, database, account, vacancy, "the form had no questions")
		}
		if err := formread.Save(ctx, database, account, vacancy, form, formread.StateRead, "", now()); err != nil {
			return err
		}
		after, _, err := formread.Load(ctx, database, account, vacancy)
		if err != nil || string(j.Params) == formread.Recheck && !formread.Grew(stored.Fields, after.Fields) {
			return err
		}
		return answerStored(ctx, j, database, cat, answerer, vacancy, after)
	}
	unread := func(form formread.Form, state, reason string) error {
		if stored.FromSite() {
			return formread.Unchecked(ctx, database, account, vacancy, cmp.Or(reason, "this site's form can't be read here"))
		}
		email, err := locate.Email(ctx, database, vacancy)
		if err != nil {
			return err
		}
		if email != "" && !(have && stored.System == formread.SystemPage) {
			return draft(EmailForm())
		}
		return formread.Save(ctx, database, account, vacancy, form, state, reason, now())
	}
	for _, page := range pages {
		form, err := reader.Read(ctx, page)
		var unreadable formread.Unreadable
		var closed formread.Closed
		switch {
		case errors.Is(err, formread.ErrNoTemplate):
			continue
		case errors.As(err, &closed):
			return formread.Save(ctx, database, account, vacancy, formread.Form{URL: page, System: closed.System}, formread.StateClosed, "", now())
		case errors.As(err, &unreadable):
			return unread(formread.Form{URL: page, System: unreadable.System}, formread.StateUnreadable, unreadable.Reason)
		case err != nil && stored.FromSite() && !errors.Is(err, fetch.ErrOffline) && fetch.UserText(err) != "Error":
			return formread.Unchecked(ctx, database, account, vacancy, fetch.UserText(err))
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

func AnswerStored(ctx context.Context, j *runner.Job, database *db.DB, cat Catalogue, answerer func(vacancy int64) answer.Answerer) error {
	account, vacancy, err := runner.ParseJobSubject(j.Subject)
	if err != nil {
		return runner.Permanent(err)
	}
	rel, err := j.Lane(ctx, "net")
	if err != nil {
		return err
	}
	defer rel()
	stored, have, err := formread.Load(ctx, database, account, vacancy)
	if err != nil || !have || stored.System != formread.SystemPage || stored.State != formread.StateRead {
		return err
	}
	return answerStored(ctx, j, database, cat, answerer, vacancy, stored)
}

func answerStored(ctx context.Context, j *runner.Job, database *db.DB, cat Catalogue, answerer func(vacancy int64) answer.Answerer, vacancy int64, stored formread.Stored) error {
	subject, err := vacancyForAnswers(ctx, database, cat, vacancy)
	if err != nil {
		return err
	}
	answered, _, err := answer.Apply(ctx, database, answerer(vacancy), subject, vacancy, stored.Form)
	if err == nil {
		j.Progress(answered, len(stored.Fields), fmt.Sprintf("Answered %d of %d field(s)", answered, len(stored.Fields)))
	}
	return err
}

func stale(ctx context.Context, database *db.DB, lists Lists, account, vacancy int64, now time.Time) (bool, error) {
	fromSite, err := formread.ReadFromSite(ctx, database, account, vacancy)
	if err != nil || !fromSite {
		return false, err
	}
	confirmed, err := lists.HasConfirmedApplication(ctx, account, vacancy)
	if err != nil || confirmed {
		return false, err
	}
	return formread.CheckDue(ctx, database, account, vacancy, now)
}

func QueuePrepare(ctx context.Context, database *db.DB, lists Lists, enqueue func(runner.Spec) (int64, error), subject string) error {
	_, vacancy, err := locate.ParseSubject(subject)
	if err != nil {
		return err
	}
	accounts, err := lists.ShortlistingAccounts(ctx, vacancy)
	if err != nil {
		return err
	}
	for _, account := range accounts {
		stored, have, err := formread.Load(ctx, database, account, vacancy)
		if err != nil {
			return err
		}
		if have && stored.State != formread.StateUnsupported {
			continue
		}
		if _, err := enqueue(runner.Spec{Kind: formread.Kind, Subject: runner.JobSubject(account, vacancy)}); err != nil {
			return err
		}
	}
	return nil
}
