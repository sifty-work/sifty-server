package auth

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
)

type SearchKey struct {
	Provider string `json:"provider"`
	State    string `json:"state"`
}

func (k SearchKey) Has() bool { return k.State != models.KeyNone }

var searchStates = []string{models.KeyNone, models.KeyWorking, models.KeyRefused, models.KeyQuota}

func ReadSearchKey(ctx context.Context, database *db.DB, account int64) (SearchKey, error) {
	rows, err := database.QueryContext(ctx, `SELECT key, value FROM account_setting WHERE account = ? AND key IN ('search_provider', 'search_key_state')`, account)
	if err != nil {
		return SearchKey{}, err
	}
	defer rows.Close()
	k := SearchKey{State: models.KeyNone}
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return SearchKey{}, err
		}
		switch key {
		case "search_provider":
			k.Provider = value
		case "search_key_state":
			k.State = value
		}
	}
	return k, rows.Err()
}

func RecordSearchAnswer(ctx context.Context, database *db.DB, account int64, failure string) error {
	state := map[string]string{"": models.KeyWorking, models.FailRefused: models.KeyRefused, models.FailLimit: models.KeyQuota}[failure]
	if state == "" {
		return nil
	}
	_, err := database.ExecContext(ctx, `INSERT OR REPLACE INTO account_setting (account, key, value) VALUES (?, 'search_key_state', ?)`, account, state)
	return err
}

func setSearchKey(ctx context.Context, database *db.DB, account int64, k SearchKey) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, kv := range [][2]string{{"search_provider", k.Provider}, {"search_key_state", k.State}} {
		if _, err := tx.ExecContext(ctx, `INSERT OR REPLACE INTO account_setting (account, key, value) VALUES (?, ?, ?)`, account, kv[0], kv[1]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func searchProviderNames() string {
	names := make([]string, len(config.OwnSearchProviders))
	for i, p := range config.OwnSearchProviders {
		names[i] = strconv.Quote(p.Name)
	}
	return strings.Join(names, " or ")
}

func RegisterSearchKeyRoutes(mux *http.ServeMux, logger *slog.Logger, database *db.DB) {
	server.Handle(mux, "GET /api/account/search-key", logger, func(r *http.Request, _ struct{}) (SearchKey, error) {
		return ReadSearchKey(r.Context(), database, server.Account(r.Context()))
	})
	server.Handle(mux, "POST /api/extension/search-key", logger, func(r *http.Request, p SearchKey) (struct{}, error) {
		if !slices.ContainsFunc(config.OwnSearchProviders, func(o config.SearchProvider) bool { return o.Name == p.Provider }) {
			return struct{}{}, apperr.Invalid{Message: "The provider must be " + searchProviderNames() + "."}
		}
		if !slices.Contains(searchStates, p.State) {
			return struct{}{}, apperr.Invalid{Message: "The key state must be none, working, refused or quota."}
		}
		return struct{}{}, setSearchKey(r.Context(), database, server.Account(r.Context()), p)
	})
}
