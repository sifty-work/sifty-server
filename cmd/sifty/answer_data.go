package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/application"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/listing"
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
		account, _, err := formread.ParseJobSubject(j.Subject)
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
	t, err := catalog.New(c.database, nil).VacancyText(ctx, id)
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
	_, company, err := catalog.New(c.database, nil).TitleCompany(ctx, id)
	return company, err
}

func (vacancyCatalogue) PlainText(html string) string { return listing.PlainText(html) }

type knownValues map[string][]answer.Value

var choiceSynonyms = map[string][]string{"man": {"male"}, "woman": {"female"}}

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
	items, err := candidate.SavedAnswers(ctx, d.database, account)
	if err != nil {
		return answer.Known{}, err
	}
	said, err := candidate.SaidItems(ctx, d.database, account, 0, "kept")
	if err != nil {
		return answer.Known{}, err
	}
	docs, err := candidate.EvidenceDocuments(ctx, d.database, account)
	if err != nil {
		return answer.Known{}, err
	}
	k := knownValues{}
	legal := strings.Fields(orElse(me.LegalName, me.DisplayName))
	if len(legal) > 0 {
		k.put("full_name", strings.Join(legal, " "))
		k.put("first_name", legal[0])
		k.put("last_name", strings.Join(legal[1:], " "))
	}
	if shown := strings.Fields(orElse(me.DisplayName, me.LegalName)); len(shown) > 0 {
		k.put("preferred_name", shown[0])
	}
	k.put("email", me.Email)
	k.put("phone", me.Phone)
	k.put("linkedin", me.LinkedIn)
	k.put("github", me.GitHub)
	k.put("x", me.X)
	k.put("website", me.Website)
	if loc := me.CurrentLocation; loc != nil {
		k.put("city", loc.City)
		k.put("country", loc.Country)
		k.put("location", joinFilled(", ", loc.City, loc.Country), loc.City, loc.Country)
	}
	var latest *candidate.Experience
	for i := range me.Experience {
		e := &me.Experience[i]
		if e.Current {
			latest = e
			break
		}
		if latest == nil || e.Start > latest.Start {
			latest = e
		}
	}
	if latest != nil {
		k.put("current_company", latest.Company)
		k.put("current_title", latest.Title)
	}
	for _, l := range me.Languages {
		k.put("languages", l.Name)
	}
	if a := me.Availability; a != nil {
		if n := a.NoticeValue; n != nil && a.NoticeUnit != "" {
			switch {
			case *n == 0:
				k.put("notice_period", "Immediately")
			case *n == 1:
				k.put("notice_period", "1 "+a.NoticeUnit)
			default:
				k.put("notice_period", fmt.Sprintf("%d %ss", *n, a.NoticeUnit))
			}
		}
		k.put("start_date", a.StartDate)
	}
	if c := prof.Compensation; c != nil && c.CashTarget != nil {
		per := ""
		if c.Period != "" {
			per = "per " + c.Period
		}
		k.put("salary", joinFilled(" ", strconv.FormatFloat(*c.CashTarget, 'f', -1, 64), c.Currency, per))
	}
	residence := ""
	if loc := me.CurrentLocation; loc != nil {
		residence = loc.Country
	}
	known := privateTerms(me)
	known.Values, known.Evidence, known.Authorized = k, candidate.EvidenceText(me, prof, docs), authorized(me.WorkAuthorizations, residence)
	known.ExtensionValues = extensionValues()
	known.Countries, known.Covered = countriesIn, covered(me.WorkAuthorizations)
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
	_, company, err := catalog.New(d.database, nil).TitleCompany(ctx, id)
	if err != nil {
		return facts, err
	}
	if facts.AppliedBefore, err = inbox.AppliedBefore(ctx, d.database, id, company); err != nil {
		return facts, err
	}
	held, err := inbox.HoldingProfiles(ctx, d.database, time.Now(), id)
	if err != nil {
		return facts, err
	}
	for _, profile := range held {
		p, err := candidate.EffectiveProfile(ctx, d.database, account, profile)
		if err != nil {
			return facts, err
		}
		h := answer.Holder{Remote: modeStance(p.WorkMode, "remote"), Hybrid: modeStance(p.WorkMode, "hybrid")}
		switch p.Relocation {
		case "yes":
			h.Relocation = answer.StanceYes
		case "no":
			h.Relocation = answer.StanceNo
		case "places":
			h.Relocation = answer.StanceOutside
			if fit.RelocatesTo(p.RelocationPlaces, facts.Countries) {
				h.Relocation = answer.StanceYes
			}
		}
		facts.Holders = append(facts.Holders, h)
	}
	return facts, nil
}

func modeStance(b candidate.Buckets, mode string) answer.Stance {
	switch b.Of(mode) {
	case candidate.Preferred, candidate.Possible:
		return answer.StanceYes
	case candidate.Unwanted, candidate.Never:
		return answer.StanceNo
	}
	return answer.StanceNone
}

func countriesIn(text string) []string {
	_, codes := placesIn(text)
	return codes
}

func covered(auths []candidate.WorkAuthorization) func(codes []string) (all, any, stated bool) {
	have := []places.Authorization{}
	for _, a := range auths {
		if a.Status == "eligible" || a.Status == "need_visa" {
			have = append(have, places.Authorization{Country: a.Country, Eligible: a.Status == "eligible"})
		}
	}
	return func(codes []string) (all, any, stated bool) {
		all = len(codes) > 0
		for _, c := range codes {
			if eligible, _ := places.Authorized(have, []string{c}); eligible {
				any = true
			} else {
				all = false
			}
		}
		return all, any, len(have) > 0
	}
}

func extensionValues() map[string][]answer.Value {
	o := candidate.Options()
	ev := map[string][]answer.Value{}
	for key, items := range map[string][]candidate.OptionItem{
		"gender":     o.Gender,
		"race":       o.Race,
		"ethnicity":  o.Ethnicity,
		"disability": o.Disability,
		"veteran":    o.VeteranStatus,
	} {
		vals := make([]answer.Value, len(items))
		for i, item := range items {
			match := append([]string{item.Value}, choiceSynonyms[item.Value]...)
			vals[i] = answer.Value{Text: item.Label, Match: match}
		}
		ev[key] = vals
	}
	return ev
}

func privateTerms(me candidate.MeData) answer.Known {
	return answer.Known{Contacts: []string{me.Email, me.Phone, me.LinkedIn, me.GitHub, me.X, me.Website}, Names: []string{me.LegalName, me.DisplayName}}
}

func joinFilled(sep string, parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), sep)
}

func orElse(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func authorized(auths []candidate.WorkAuthorization, residence string) func(label string) (bool, string, bool) {
	return func(label string) (bool, string, bool) {
		auths := slices.DeleteFunc(slices.Clone(auths), func(a candidate.WorkAuthorization) bool {
			return a.Status != "eligible" && a.Status != "need_visa"
		})
		name, named := placesIn(label)
		if name == "" && answer.AsksResidence(label) {
			if name, named = strings.TrimSpace(residence), places.Codes(residence); len(named) == 0 {
				return false, "", false
			}
		}
		if name == "" {
			return len(auths) == 1 && auths[0].Status == "eligible", "", len(auths) == 1
		}
		if len(auths) == 0 {
			return false, "", false
		}
		have := make([]places.Authorization, len(auths))
		for i, a := range auths {
			have[i] = places.Authorization{Country: a.Country, Eligible: a.Status == "eligible"}
		}
		eligible, listed := places.Authorized(have, named)
		if eligible {
			return true, "", true
		}
		if listed {
			return false, "", true
		}
		return false, "My data has no work authorization for " + name, true
	}
}

func placesIn(label string) (first string, codes []string) {
	words := strings.Fields(label)
	for i := 0; i < len(words); i++ {
		for n := min(4, len(words)-i); n > 0; n-- {
			phrase := strings.Trim(strings.Join(words[i:i+n], " "), `?,;:!"'()`)
			cs := places.Codes(phrase)
			if len(cs) == 0 {
				phrase = strings.TrimSuffix(phrase, ".")
				cs = places.Codes(phrase)
			}
			if len(cs) == 0 || !properName(phrase) || (len(strings.ReplaceAll(phrase, ".", "")) <= 3 && phrase != strings.ToUpper(phrase)) {
				continue
			}
			codes = append(codes, cs...)
			if first == "" {
				first = phrase
			}
			i += n - 1
			break
		}
	}
	return first, codes
}

func properName(phrase string) bool {
	for i, w := range strings.Fields(phrase) {
		if r := []rune(w)[0]; !unicode.IsUpper(r) && (i == 0 || (w != "of" && w != "and" && w != "the")) {
			return false
		}
	}
	return true
}
