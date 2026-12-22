package auth

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
)

const keyNotConnected = "not-connected"

type Choice struct {
	Provider      string `json:"provider"`
	ModelCheck    string `json:"modelCheck"`
	ModelAnswers  string `json:"modelAnswers"`
	AllowPaidBulk bool   `json:"allowPaidBulk"`
	DailyLimit    int    `json:"dailyLimit"`
	KeyState      string `json:"keyState"`

	KeyAt      time.Time                `json:"-"`
	TodayCalls int                      `json:"todayCalls"`
	Providers  []config.AccountProvider `json:"providers"`
}

type ChoicePatch struct {
	Provider      *string `json:"provider,omitempty"`
	ModelCheck    *string `json:"modelCheck,omitempty"`
	ModelAnswers  *string `json:"modelAnswers,omitempty"`
	AllowPaidBulk *bool   `json:"allowPaidBulk,omitempty"`
	DailyLimit    *int    `json:"dailyLimit,omitempty"`
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func readChoice(ctx context.Context, q querier, account int64) (Choice, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, value FROM account_setting WHERE account = ? AND key LIKE 'model\_%' ESCAPE '\'`, account)
	if err != nil {
		return Choice{}, err
	}
	defer rows.Close()
	var c Choice
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return Choice{}, err
		}
		switch key {
		case "model_provider":
			c.Provider = value
		case "model_check":
			c.ModelCheck = value
		case "model_answers":
			c.ModelAnswers = value
		case "model_paid_bulk":
			c.AllowPaidBulk = value == "1"
		case "model_daily_limit":
			c.DailyLimit, _ = strconv.Atoi(value)
		case "model_key_state":
			c.KeyState = value
		case "model_key_state_at":
			c.KeyAt, _ = time.Parse(time.RFC3339, value)
		}
	}
	return c, rows.Err()
}

func ReadChoice(ctx context.Context, database *db.DB, account int64) (Choice, error) {
	return readChoice(ctx, database, account)
}

func (c Choice) hasKey() bool { return c.KeyState != "" && c.KeyState != models.KeyNone }

func HasOwnModel(ctx context.Context, database *db.DB, account int64) (bool, error) {
	c, err := readChoice(ctx, database, account)
	return c.hasKey(), err
}

func MayWorkInAdvance(ctx context.Context, database *db.DB, account int64) (bool, error) {
	c, err := readChoice(ctx, database, account)
	return c.hasKey() && c.AllowPaidBulk, err
}

func RecordAnswer(ctx context.Context, database *db.DB, account int64, failure string, at time.Time) error {
	state := map[string]string{"": models.KeyWorking, models.FailRefused: models.KeyRefused, models.FailLimit: models.KeyWaiting}[failure]
	if state == "" {
		return nil
	}
	return SetKeyState(ctx, database, account, state, at)
}

func SetKeyState(ctx context.Context, database *db.DB, account int64, state string, at time.Time) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, kv := range [][2]string{{"model_key_state", state}, {"model_key_state_at", at.UTC().Format(time.RFC3339)}} {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO account_setting (account, key, value) VALUES (?, ?, ?)`, account, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c Choice) Effective(now time.Time) string {
	switch {
	case c.KeyState == "" || c.KeyState == models.KeyNone:
		return models.KeyNone
	case c.KeyState == models.KeyWaiting && now.After(c.KeyAt.Add(models.KeyHoldFor)):
		return models.KeyWorking
	}
	return c.KeyState
}

func (c Choice) shown(now time.Time, present bool) string {
	state := c.Effective(now)
	if state != models.KeyNone && !present {
		return keyNotConnected
	}
	return state
}

func providerNames() string {
	names := make([]string, len(config.AccountProviders))
	for i, p := range config.AccountProviders {
		names[i] = strconv.Quote(p.Name)
	}
	return strings.Join(names, " or ")
}

func offered(provider, model string) bool {
	return model == "" || slices.ContainsFunc(config.AccountProviders, func(p config.AccountProvider) bool {
		return p.Name == provider && slices.ContainsFunc(p.Models, func(m config.AccountModel) bool { return m.Name == model })
	})
}

func SetChoice(ctx context.Context, database *db.DB, account int64, p ChoicePatch) (Choice, error) {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return Choice{}, err
	}
	defer tx.Rollback()
	c, err := readChoice(ctx, tx, account)
	if err != nil {
		return Choice{}, err
	}
	var writes [][2]string
	change := false
	if p.Provider != nil {
		if *p.Provider != "" && !slices.ContainsFunc(config.AccountProviders, func(o config.AccountProvider) bool { return o.Name == *p.Provider }) {
			return Choice{}, apperr.Invalid{Message: "The provider must be " + providerNames() + "."}
		}
		change = *p.Provider != c.Provider
		c.Provider = *p.Provider
		writes = append(writes, [2]string{"model_provider", c.Provider})
		if change {
			c.KeyState = models.KeyNone
			writes = append(writes, [2]string{"model_key_state", c.KeyState})
		}
	}
	for _, m := range []struct {
		key  string
		sent *string
		to   *string
	}{{"model_check", p.ModelCheck, &c.ModelCheck}, {"model_answers", p.ModelAnswers, &c.ModelAnswers}} {
		switch {
		case m.sent != nil:
			*m.to = *m.sent
		case change:
			*m.to = ""
		default:
			continue
		}
		if !offered(c.Provider, *m.to) {
			return Choice{}, apperr.Invalid{Message: "This provider does not offer that model."}
		}
		writes = append(writes, [2]string{m.key, *m.to})
	}
	if p.AllowPaidBulk != nil {
		c.AllowPaidBulk = *p.AllowPaidBulk
		writes = append(writes, [2]string{"model_paid_bulk", map[bool]string{false: "0", true: "1"}[c.AllowPaidBulk]})
	}
	if p.DailyLimit != nil {
		if *p.DailyLimit < 0 {
			return Choice{}, apperr.Invalid{Message: "The daily limit cannot be negative."}
		}
		c.DailyLimit = *p.DailyLimit
		writes = append(writes, [2]string{"model_daily_limit", strconv.Itoa(c.DailyLimit)})
	}
	for _, kv := range writes {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO account_setting (account, key, value) VALUES (?, ?, ?)`, account, kv[0], kv[1]); err != nil {
			return Choice{}, err
		}
	}
	return c, tx.Commit()
}

type ModelKeyView struct {
	Provider string `json:"provider"`
	KeyState string `json:"keyState"`
}

type ModelKeyPost struct {
	State string `json:"state"`
}

func RegisterChoiceRoutes(mux *http.ServeMux, logger *slog.Logger, database *db.DB, today func(context.Context, int64) int, present func(int64) bool, now func() time.Time) {
	resp := func(ctx context.Context, c Choice, err error) (Choice, error) {
		account := server.Account(ctx)
		c.TodayCalls, c.Providers = today(ctx, account), config.AccountProviders
		c.KeyState = c.shown(now(), present(account))
		return c, err
	}
	server.Handle(mux, "GET /api/account/models", logger, func(r *http.Request, _ struct{}) (Choice, error) {
		c, err := readChoice(r.Context(), database, server.Account(r.Context()))
		return resp(r.Context(), c, err)
	})
	server.Handle(mux, "PATCH /api/account/models", logger, func(r *http.Request, p ChoicePatch) (Choice, error) {
		c, err := SetChoice(r.Context(), database, server.Account(r.Context()), p)
		return resp(r.Context(), c, err)
	})
	server.Handle(mux, "GET /api/extension/model-key", logger, func(r *http.Request, _ struct{}) (ModelKeyView, error) {
		c, err := readChoice(r.Context(), database, server.Account(r.Context()))
		return ModelKeyView{Provider: c.Provider, KeyState: c.shown(now(), true)}, err
	})
	server.Handle(mux, "POST /api/extension/model-key", logger, func(r *http.Request, p ModelKeyPost) (struct{}, error) {
		if !slices.Contains([]string{models.KeyWorking, models.KeyRefused, models.KeyWaiting}, p.State) {
			return struct{}{}, apperr.Invalid{Message: "The key state must be working, refused or waiting."}
		}
		account := server.Account(r.Context())
		c, err := readChoice(r.Context(), database, account)
		if err != nil {
			return struct{}{}, err
		}
		if c.Provider == "" {
			return struct{}{}, apperr.Invalid{Message: "Choose a provider in Settings › Models first."}
		}
		return struct{}{}, SetKeyState(r.Context(), database, account, p.State, now())
	})
}
