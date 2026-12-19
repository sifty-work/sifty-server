package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	siftyapi "github.com/sifty-works/sifty-server/api"
	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/application"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/mail"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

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
	sourceNames func(context.Context) map[string]string,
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
	ownModel func(context.Context, int64) (bool, error),
	finder locate.Finder,
) {
	auth.RegisterChoiceRoutes(mux, logger, database, gate.TodayAccountCalls, func(account int64) bool { return gate.Relay().Present(account) }, now)
	auth.RegisterSearchKeyRoutes(mux, logger, database)
	server.HandleRaw(mux, "GET /api/extension/tasks", models.RelayTask{}, models.RelayTasksHandler(gate, server.Account, col.Polled))
	recordAnswer := func(ctx context.Context, account int64, failure string) error {
		return auth.RecordAnswer(ctx, database, account, failure, now())
	}
	recordSearch := func(ctx context.Context, account int64, failure string) error {
		return auth.RecordSearchAnswer(ctx, database, account, failure)
	}
	server.Handle(mux, "POST /api/extension/tasks/{id}", logger, models.RelayAnswerHandler(gate, server.Account, recordAnswer, recordSearch))
	enqueueSpec := func(s runner.Spec) (int64, error) {
		if r == nil {
			return 0, nil
		}
		if err := mayQueue(context.Background(), database, ownModel, s.Kind, s.Subject); err != nil {
			return 0, err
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
	controller := func() config.ControllerConfig { return gate.Store().Get().Controller }
	server.Handle(mux, "GET /api/version", logger, server.VersionHandler(version, siftyapi.Sha256(), collectActive, accounts.Providers, auth.Messages, controller))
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
	inbox.RegisterRoutes(mux, database, now, logger, collectActive, sourceNames, rules, recomputeFit, enqueueWork, rd.opened, locate.RequestSearch, locate.Page,
		func(ctx context.Context, accountID int64) bool {
			ok, err := flags.Enabled(ctx, features.DismissReasons, accountID)
			if err != nil {
				logger.WarnContext(ctx, "inbox: flag read failed", "flag", features.DismissReasons, "account", accountID, "err", err)
			}
			return ok
		})
	application.RegisterRoutes(mux, logger, database, enqueueSpec, func(kind, class string, vacancy ...int64) models.Model {
		return memberModel{source, kind, class, vacancy}
	}, answerData{database}, vacancyCatalogue{database}, applicationLists{database}, finder, now)
	var classifyReady func() error
	if modelReady != nil {
		classifyReady = func() error { return modelReady(jobKinds["classify_facts"].work) }
	}
	candidate.RegisterRoutes(mux, database, filesDir, readers, profileOwners{database}, logger, recomputeFit, enqueue, answer.IsSensitiveLabel, classifyReady)
	server.Handle(mux, "GET /api/facts/sources", logger, fit.FactSourcesHandler(database))
	server.Handle(mux, "POST /api/documents/{id}/cancel", logger, candidate.CancelAnalysisHandler(database, cancel))
	col.RegisterRoutes(mux)
	if accounts != nil {
		accounts.AdmitNewAccounts(func(ctx context.Context) (bool, error) { return flags.Enabled(ctx, features.SignUp, 0) })
	}
	auth.RegisterSessionRoutes(mux, logger, accounts, site, sender)
	auth.RegisterOAuthRoutes(mux, logger, accounts, site)
	removeFiles := func(account int64) error { return candidate.RemoveAccountFiles(filesDir, account) }
	auth.RegisterAdminRoutes(mux, logger, accounts, accountOwners{}, removeFiles)
	features.RegisterRoutes(mux, logger, flags, auth.HasSession(accounts))
	answer.RegisterExtensionRoutes(mux, logger, database, vacancyCatalogue{database}, answer.Coded{Data: answerData{database}}, finder, answerData{database}.Holding, answerData{database}.Shortlisted, enqueueSpec)
}
