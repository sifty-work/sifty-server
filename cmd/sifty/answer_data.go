package main

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/application"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/places"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

type answerData struct{ database *db.DB }

func (d answerData) account(ctx context.Context) (int64, error) {
	if id := server.Account(ctx); id != 0 {
		return id, nil
	}
	return 0, errors.New("answer data: no account")
}

func (d answerData) SaveQA(ctx context.Context, question, answerText, company string, vacancy int64, at time.Time) error {
	if answer.IsSensitiveLabel(question) {
		return apperr.Invalid{Message: "Answers to this question are kept in the Sifty extension only."}
	}
	account, err := d.account(ctx)
	if err != nil {
		return err
	}
	return candidate.SaveQA(ctx, d.database, account, question, answerText, company, vacancy, at)
}

func (d answerData) SaveSaid(ctx context.Context, fact, company string, vacancy int64, question string, at time.Time) (application.SaidItem, error) {
	account, err := d.account(ctx)
	if err != nil {
		return application.SaidItem{}, err
	}
	item, err := candidate.SaveSaid(ctx, d.database, account, fact, company, vacancy, question, at)
	return application.SaidItem(item), err
}

func forAccount(run func(context.Context, *runner.Job) error) func(context.Context, *runner.Job) error {
	return func(ctx context.Context, j *runner.Job) error {
		account, _, err := runner.ParseJobSubject(j.Subject)
		if err != nil {
			return runner.Permanent(err)
		}
		return run(server.WithAccount(ctx, account), j)
	}
}

type vacancyCatalogue struct{ database *db.DB }

func (c vacancyCatalogue) ResolveVacancy(ctx context.Context, id int64) (int64, error) {
	return inbox.ResolveVacancy(ctx, c.database, id)
}

func (c vacancyCatalogue) VacancyText(ctx context.Context, id int64) (answer.Vacancy, error) {
	t, err := catalog.VacancyTextByID(ctx, c.database, id)
	if err != nil {
		return answer.Vacancy{}, err
	}
	body, err := catalog.Body(t.Body)
	if err != nil {
		return answer.Vacancy{}, err
	}
	return answer.Vacancy{Title: t.Title, Company: t.Company, Text: listing.PlainText(body)}, nil
}

func (c vacancyCatalogue) Company(ctx context.Context, id int64) (string, error) {
	_, company, err := catalog.TitleCompany(ctx, c.database, id)
	return company, err
}

func (vacancyCatalogue) PlainText(html string) string { return listing.PlainText(html) }

type knownValues map[string][]answer.Value

var stances = map[candidate.Stance]answer.Stance{
	candidate.StanceNone:    answer.StanceNone,
	candidate.StanceYes:     answer.StanceYes,
	candidate.StanceNo:      answer.StanceNo,
	candidate.StanceOutside: answer.StanceOutside,
}

func (k knownValues) put(key, text string, match ...string) {
	if text = strings.TrimSpace(text); text != "" {
		k[key] = append(k[key], answer.Value{Text: text, Match: match})
	}
}

func (d answerData) Known(ctx context.Context) (answer.Known, error) {
	account, err := d.account(ctx)
	if err != nil {
		return answer.Known{}, err
	}
	me, err := candidate.LoadMe(ctx, d.database, account)
	if err != nil {
		return answer.Known{}, err
	}
	profileID, err := candidate.ActiveProfileID(ctx, d.database, account)
	if err != nil {
		return answer.Known{}, err
	}
	prof, err := candidate.EffectiveProfile(ctx, d.database, account, profileID)
	if err != nil {
		return answer.Known{}, err
	}
	items, err := candidate.SavedAnswers(ctx, d.database, profileOwners{d.database}, account)
	if err != nil {
		return answer.Known{}, err
	}
	said, err := candidate.SaidItems(ctx, d.database, profileOwners{d.database}, account, 0, "kept")
	if err != nil {
		return answer.Known{}, err
	}
	docs, err := candidate.EvidenceDocuments(ctx, d.database, account)
	if err != nil {
		return answer.Known{}, err
	}
	k := knownValues{}
	names := me.Names()
	k.put("full_name", names.Full)
	k.put("first_name", names.First)
	k.put("last_name", names.Last)
	k.put("preferred_name", names.Preferred)
	k.put("email", me.Email)
	k.put("phone", me.Phone)
	k.put("linkedin", me.LinkedIn)
	k.put("github", me.GitHub)
	k.put("x", me.X)
	k.put("website", me.Website)
	if loc := me.CurrentLocation; loc != nil {
		k.put("city", loc.City)
		k.put("country", loc.Country)
		k.put("location", loc.Text(), loc.City, loc.Country)
	}
	if latest := me.LatestJob(); latest != nil {
		k.put("current_company", latest.Company)
		k.put("current_title", latest.Title)
	}
	for _, l := range me.Languages {
		k.put("languages", l.Name)
	}
	if a := me.Availability; a != nil {
		k.put("notice_period", a.NoticeText())
		k.put("start_date", a.StartDate)
	}
	if c := prof.Compensation; c != nil {
		k.put("salary", c.SalaryText())
	}
	known := privateTerms(me)
	known.Values, known.Evidence = k, candidate.EvidenceText(me, prof, docs)
	known.ExtensionValues = map[string][]answer.Value{}
	for key, choices := range candidate.ExtensionChoices() {
		values := make([]answer.Value, len(choices))
		for i, c := range choices {
			values[i] = answer.Value{Text: c.Label, Match: c.Match}
		}
		known.ExtensionValues[key] = values
	}
	have := me.HeldAuthorizations()
	known.Countries, known.Covered, known.Authorizations = places.CountriesIn, places.Covered(have), len(have) > 0
	known.AppliedTo = func(company string, except int64) (bool, error) {
		return inbox.AppliedBefore(ctx, d.database, except, company)
	}
	for _, e := range me.Experience {
		if e.Company = strings.TrimSpace(e.Company); e.Company != "" {
			known.Employers = append(known.Employers, e.Company)
		}
	}
	for _, q := range items {
		known.QA = append(known.QA, answer.QA{Question: q.Question, Answer: q.Answer, Company: q.Company})
	}
	for _, s := range said {
		known.Said = append(known.Said, answer.Said{Text: s.Text, Company: s.Company})
	}
	return known, nil
}

func (d answerData) Vacancy(ctx context.Context, id int64) (answer.VacancyFacts, error) {
	account, err := d.account(ctx)
	if err != nil {
		return answer.VacancyFacts{}, err
	}
	var facts answer.VacancyFacts
	v, _, _, ok, err := fit.LoadVacancy(ctx, d.database, id)
	if err != nil {
		return facts, err
	}
	if ok {
		facts.Countries = fit.Countries(v)
	}
	held, err := inbox.HoldingProfiles(ctx, d.database, time.Now(), id)
	if err != nil {
		return facts, err
	}
	for _, holder := range held {
		p, err := candidate.EffectiveProfile(ctx, d.database, account, holder.Profile)
		if err != nil {
			return facts, err
		}
		facts.Holders = append(facts.Holders, answer.Holder{
			Relocation: stances[p.RelocationStance(facts.Countries)],
			Remote:     stances[p.WorkMode.ModeStance("remote")],
			Hybrid:     stances[p.WorkMode.ModeStance("hybrid")],
		})
	}
	return facts, nil
}

func (d answerData) Holding(ctx context.Context, id int64) (string, int64, bool, error) {
	return inbox.Holding(ctx, d.database, time.Now(), id)
}

func (d answerData) Shortlisted(ctx context.Context) ([]locate.Vacancy, error) {
	found, err := inbox.ShortlistedVacancies(ctx, d.database, time.Now())
	if err != nil {
		return nil, err
	}
	out := make([]locate.Vacancy, len(found))
	for i, f := range found {
		out[i] = locate.Vacancy{ID: f.ID, Title: f.Title, Company: f.Company}
	}
	return out, nil
}

func privateTerms(me candidate.MeData) answer.Known {
	return answer.Known{Contacts: []string{me.Email, me.Phone, me.LinkedIn, me.GitHub, me.X, me.Website}, Names: []string{me.LegalName, me.DisplayName}}
}
