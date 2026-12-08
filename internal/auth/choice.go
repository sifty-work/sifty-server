package auth

import (
	"context"
	"database/sql"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/server"
)

type Choice struct {
	Provider      string `json:"provider"`
	ModelCheck    string `json:"modelCheck"`
	ModelAnswers  string `json:"modelAnswers"`
	AllowPaidBulk bool   `json:"allowPaidBulk"`
	DailyLimit    int    `json:"dailyLimit"`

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
		}
	}
	return c, rows.Err()
}

func HasOwnModel(_ context.Context, _ *db.DB, _ int64) bool { return false }

func providerNames() string {
	names := make([]string, len(config.AccountProviders))
	for i, p := range config.AccountProviders {
		names[i] = strconv.Quote(p.Name)
	}
	return strings.Join(names, " or ")
}

func offered(provider, model string) bool {
	return model == "" || slices.ContainsFunc(config.AccountProviders, func(p config.AccountProvider) bool {
		return p.Name == provider && slices.Contains(p.Models, model)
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

func RegisterChoiceRoutes(mux *http.ServeMux, logger *slog.Logger, database *db.DB, today func(context.Context, int64) int) {
	resp := func(ctx context.Context, c Choice, err error) (Choice, error) {
		c.TodayCalls, c.Providers = today(ctx, server.Account(ctx)), config.AccountProviders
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
}
