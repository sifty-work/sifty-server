package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
)

const relayLongPoll = 20

type relayAnswerPost struct {
	Text      string `json:"text,omitempty"`
	InTokens  int    `json:"inTokens,omitempty"`
	OutTokens int    `json:"outTokens,omitempty"`
	Failure   string `json:"failure,omitempty"`
}

type accountChoices struct {
	database *db.DB
	now      func() time.Time
}

func (a accountChoices) Choice(ctx context.Context, account int64) (models.AccountChoice, error) {
	c, err := auth.ReadChoice(ctx, a.database, account)
	return models.AccountChoice{Provider: c.Provider, ModelCheck: c.ModelCheck, ModelAnswers: c.ModelAnswers, AllowPaidBulk: c.AllowPaidBulk, DailyLimit: c.DailyLimit, KeyState: c.Effective(a.now()), KeyAt: c.KeyAt}, err
}

func newGate(database *db.DB, store *config.Store, offline bool, secrets *models.Secrets, logger *slog.Logger, now func() time.Time, after func(time.Duration) <-chan time.Time) *models.Gate {
	gate := models.NewGate(database, store, offline, secrets, logger)
	gate.UseAccounts(accountChoices{database, now})
	gate.UseClock(now, after)
	return gate
}

func registerRelayRoutes(mux *http.ServeMux, logger *slog.Logger, gate *models.Gate, database *db.DB, now func() time.Time) {
	server.HandleRaw(mux, "GET /api/extension/tasks", models.RelayTask{}, func(w http.ResponseWriter, r *http.Request) {
		wait := relayLongPoll
		if n, err := strconv.Atoi(r.URL.Query().Get("wait")); err == nil && n > 0 && n < wait {
			wait = n
		}
		task, ok := gate.Relay().Take(r.Context(), server.Account(r.Context()), time.Duration(wait)*time.Second)
		if !ok {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(task)
	})
	server.Handle(mux, "POST /api/extension/tasks/{id}", logger, func(r *http.Request, p relayAnswerPost) (struct{}, error) {
		if p.Failure != "" && !slices.Contains([]string{models.FailRefused, models.FailLimit, models.FailFailed}, p.Failure) {
			return struct{}{}, apperr.Invalid{Message: "The failure must be refused, limit or failed."}
		}
		account := server.Account(r.Context())
		if !gate.Relay().Answer(account, r.PathValue("id"), models.RelayAnswer{Text: p.Text, InTokens: p.InTokens, OutTokens: p.OutTokens, Failure: p.Failure}) {
			return struct{}{}, apperr.NotFound{Message: "That call is not waiting for an answer."}
		}
		return struct{}{}, auth.RecordAnswer(r.Context(), database, account, p.Failure, now())
	})
}
