package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
)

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
