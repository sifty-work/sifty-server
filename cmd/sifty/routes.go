package main

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	siftyapi "github.com/sifty-works/sifty-server/api"
	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/application"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/mail"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

type VersionResp struct {
	Version    string `json:"version"`
	API        string `json:"api"`
	Collecting bool   `json:"collecting"`

	Controller     *config.ControllerConfig `json:"controller,omitempty"`
	SignIn         []string                 `json:"signIn"`
	SignInMessages map[string]string        `json:"signInMessages,omitempty"`
}

type classifyFactsResp struct {
	Pending bool `json:"pending"`
}

func enqueueRecomputeFit(database *db.DB, r *runner.Runner, log *slog.Logger, rd *reading) func() {
	return func() {
		if err := queueAnalysis(context.Background(), database, r); err != nil {
			log.Warn("analysis not queued", "err", err)
		}
		if err := rd.queue(context.Background()); err != nil {
			log.Warn("reading not queued", "err", err)
		}
		r.Enqueue(runner.Spec{Kind: "recompute_fit"})
	}
}

func registerAllRoutes(
	mux *http.ServeMux,
	logger *slog.Logger,
	gate *models.Gate,
	database *db.DB,
	now func() time.Time,
	collectActive func() bool,
	sourceNames func() map[string]string,
	rules func() fit.Rules,
	recomputeFit func(),
	filesDir string,
	readers candidate.Readers,
	col *collect.Collector,
	r *runner.Runner,
	modelReady func(kind string) error,
	logsDir string,
	heldKeys func() []string,
	rd *reading,
	source modelSource,
	search *websearch.Client,
	accounts *auth.Store,
	site string,
	sender mail.Sender,
	flags *features.Flags,
	ownModel func(context.Context, int64) bool,
	broker *relayBroker,
) {
	enqueueSpec := func(s runner.Spec) (int64, error) {
		if r == nil {
			return 0, nil
		}
		if s.Kind == shortlistcheck.Kind && s.SerialKey == "" && database != nil {
			s.SerialKey = shortlistcheck.SubjectSerialKey(context.Background(), database, s.Subject)
		}
		id, adopted, err := r.AdoptInterrupted(s.Kind, s.Subject)
		switch {
		case err != nil:
			return 0, err
		case s.Kind == shortlistcheck.Kind:
			return r.PlaceFirst(s)
		case adopted:
			return id, nil
		}
		return r.Enqueue(s)
	}
	enqueue := func(kind, subject string) (int64, error) {
		return enqueueSpec(runner.Spec{Kind: kind, Subject: subject})
	}
	cancel := func(kind, subject string) error {
		if r == nil {
			return nil
		}
		for _, j := range r.Active(kind) {
			if j.Subject == subject {
				return r.Cancel(j.ID)
			}
		}
		return nil
	}
	enqueueWork := func(kind, subject string) (int64, error) {
		if modelReady != nil && jobKinds[kind].work != "" {
			if err := modelReady(kind); err != nil {
				return 0, err
			}
		}
		id, err := enqueue(kind, subject)
		if err != nil {
			logger.Warn("work not queued", "kind", kind, "subject", subject, "err", err)
		}
		return id, err
	}
	server.Handle(mux, "GET /api/version", logger, func(*http.Request, struct{}) (VersionResp, error) {
		resp := VersionResp{Version: version, API: siftyapi.Sha256(), Collecting: collectActive != nil && collectActive(), SignIn: accounts.Providers()}
		if len(resp.SignIn) > 0 {
			resp.SignInMessages = auth.Messages
		}
		if c := gate.Store().Get().Controller; c.Name != "" || c.Address != "" || c.Email != "" {
			resp.Controller = &c
		}
		return resp, nil
	})
	server.HandleAdmin(mux, "POST /api/providers/{name}/check", logger, models.CheckProviderHandler(gate))
	server.Handle(mux, "GET /api/work", logger, workHandler(database, gate, r, now))
	server.HandleAdmin(mux, "GET /api/logs", logger, logsHandler(database, r, now, logsDir, heldKeys))
	server.HandleAdmin(mux, "GET /api/models", logger, models.ModelsHandler(gate))
	server.HandleAdmin(mux, "PATCH /api/models", logger, models.PatchModelsHandler(gate, recomputeFit))
	server.HandleAdmin(mux, "GET /api/settings/file", logger, models.SettingsFileHandler(gate))
	server.HandleAdmin(mux, "PUT /api/settings/file", logger, models.PutSettingsFileHandler(gate, recomputeFit))
	server.HandleAdmin(mux, "GET /api/vacancy-page", logger, fit.VacancyPageHandler(gate.Store))
	server.HandleAdmin(mux, "PATCH /api/vacancy-page", logger, fit.PatchVacancyPageHandler(gate.Store))
	server.HandleAdmin(mux, "GET /api/web-search", logger, search.Handler())
	server.HandleAdmin(mux, "PATCH /api/web-search", logger, search.PatchHandler())
	inbox.RegisterRoutes(mux, database, now, logger, collectActive, sourceNames, rules, recomputeFit, enqueueWork, rd.opened, locate.RequestSearch, locate.Page)
	application.RegisterRoutes(mux, logger, database, enqueueSpec, func(kind, class string, vacancy ...int64) models.Model {
		return memberModel{source: source, kind: kind, class: class, vacancy: vacancy}
	}, answerData{database}, vacancyCatalogue{database}, now, ownModel)
	candidate.RegisterRoutes(mux, database, filesDir, readers, logger, recomputeFit, enqueue, answer.IsSensitiveLabel, ownModel)
	server.Handle(mux, "GET /api/facts/sources", logger, func(r *http.Request, _ struct{}) (map[string]string, error) {
		return fit.FactSources(r.Context(), database, server.Account(r.Context()))
	})
	server.Handle(mux, "POST /api/facts/classify", logger, func(r *http.Request, _ struct{}) (classifyFactsResp, error) {
		account := server.Account(r.Context())
		if ownModel != nil && !ownModel(r.Context(), account) {
			return classifyFactsResp{}, apperr.Forbidden{Message: "Add your key in the Sifty extension (Settings › Models)."}
		}
		waiting, err := candidate.HasUnclassified(r.Context(), database, account)
		if err != nil || !waiting || (modelReady != nil && modelReady(jobKinds["classify_facts"].work) != nil) {
			return classifyFactsResp{}, err
		}
		id, err := enqueue("classify_facts", strconv.FormatInt(account, 10))
		return classifyFactsResp{Pending: id != 0}, err
	})
	server.Handle(mux, "POST /api/documents/{id}/cancel", logger, candidate.CancelAnalysisHandler(database, cancel))
	col.RegisterRoutes(mux)
	if accounts != nil {
		accounts.AdmitNewAccounts(func(ctx context.Context) (bool, error) { return flags.Enabled(ctx, features.SignUp, 0) })
	}
	registerSession(mux, logger, accounts, site, sender, flags)
	registerOAuth(mux, logger, accounts, site)
	registerAdmin(mux, logger, accounts, filesDir)
	registerFlags(mux, logger, accounts, flags)
	answer.RegisterExtensionRoutes(mux, logger, database, answer.Coded{Data: answerData{database}}, listing.Canonical)
	server.Handle(mux, "GET /api/account/models", logger, accountModelsGetHandler(database, gate, broker))
	server.Handle(mux, "PATCH /api/account/models", logger, accountModelsPatchHandler(database))
	if broker != nil && gate != nil {
		registerRelayRoutes(mux, logger, broker, gate)
	}
}

type accountProviderOption struct {
	Name   string   `json:"name"`
	Models []string `json:"models"`
}

var accountProviderOptions = []accountProviderOption{
	{Name: "anthropic", Models: []string{"claude-haiku-5-5", "claude-sonnet-5-5"}},
	{Name: "openai", Models: []string{"gpt-4o-mini", "gpt-4o"}},
}

type accountChoiceResp struct {
	Provider      string                  `json:"provider"`
	ModelCheck    string                  `json:"modelCheck"`
	ModelAnswers  string                  `json:"modelAnswers"`
	AllowPaidBulk bool                    `json:"allowPaidBulk"`
	DailyLimit    int                     `json:"dailyLimit"`
	TodayCalls    int                     `json:"todayCalls"`
	Providers     []accountProviderOption `json:"providers"`
	KeyState      string                  `json:"keyState,omitempty"`
	KeySavedAt    *time.Time              `json:"keySavedAt,omitempty"`
}

type accountChoicePatch struct {
	Provider      *string `json:"provider,omitempty"`
	ModelCheck    *string `json:"modelCheck,omitempty"`
	ModelAnswers  *string `json:"modelAnswers,omitempty"`
	AllowPaidBulk *bool   `json:"allowPaidBulk,omitempty"`
	DailyLimit    *int    `json:"dailyLimit,omitempty"`
}

func accountModelsGetHandler(database *db.DB, gate *models.Gate, broker *relayBroker) func(*http.Request, struct{}) (accountChoiceResp, error) {
	return func(r *http.Request, _ struct{}) (accountChoiceResp, error) {
		accountID := server.Account(r.Context())
		c, err := auth.GetChoice(r.Context(), database, accountID)
		if err != nil {
			return accountChoiceResp{}, err
		}
		todayCalls := 0
		if gate != nil {
			todayCalls = gate.TodayAccountCalls(r.Context(), accountID)
		}
		resp := accountChoiceResp{
			Provider:      c.Provider,
			ModelCheck:    c.ModelCheck,
			ModelAnswers:  c.ModelAnswers,
			AllowPaidBulk: c.AllowPaidBulk,
			DailyLimit:    c.DailyLimit,
			TodayCalls:    todayCalls,
			Providers:     accountProviderOptions,
		}
		if gate != nil && c.Provider != "" {
			resp.KeyState = gate.AccountKeyState(accountID)
			resp.KeySavedAt = gate.AccountKeySavedAt(accountID)
		}
		return resp, nil
	}
}

func accountModelsPatchHandler(database *db.DB) func(*http.Request, accountChoicePatch) (accountChoiceResp, error) {
	return func(r *http.Request, req accountChoicePatch) (accountChoiceResp, error) {
		if req.Provider != nil {
			switch *req.Provider {
			case "", "openai", "anthropic":
			default:
				return accountChoiceResp{}, apperr.Invalid{Message: "provider must be empty, \"openai\", or \"anthropic\"."}
			}
		}
		accountID := server.Account(r.Context())
		c, err := auth.GetChoice(r.Context(), database, accountID)
		if err != nil {
			return accountChoiceResp{}, err
		}
		if req.Provider != nil {
			c.Provider = *req.Provider
		}
		if req.ModelCheck != nil {
			c.ModelCheck = *req.ModelCheck
		}
		if req.ModelAnswers != nil {
			c.ModelAnswers = *req.ModelAnswers
		}
		if req.AllowPaidBulk != nil {
			c.AllowPaidBulk = *req.AllowPaidBulk
		}
		if req.DailyLimit != nil {
			c.DailyLimit = *req.DailyLimit
		}
		if err := auth.SetChoice(r.Context(), database, accountID, c); err != nil {
			return accountChoiceResp{}, err
		}
		return accountChoiceResp{
			Provider:      c.Provider,
			ModelCheck:    c.ModelCheck,
			ModelAnswers:  c.ModelAnswers,
			AllowPaidBulk: c.AllowPaidBulk,
			DailyLimit:    c.DailyLimit,
			Providers:     accountProviderOptions,
		}, nil
	}
}
