package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/sifty-works/sifty-server/internal/db"
)

const Vacancies = `(SELECT id, identity, title, company, url, apply_url, location, tags, source_fields, published_at, published_basis, expires_at, first_seen, text_state, version, body, own_sources_only FROM vacancy) v`

const JoinCurrentVersion = `JOIN vacancy v ON v.id=f.vacancy AND v.version=f.version`

const JoinSourcesAsVS = `JOIN vacancy_source vs ON vs.vacancy_id=v.id`

const VacancyUnlisted = `COALESCE((SELECT MIN(missed)>=2 FROM vacancy_source WHERE vacancy_id=v.id),0)`

const VacanciesMatching = `SELECT rowid FROM vacancy_fts WHERE vacancy_fts MATCH ?`

func VacancyHasSource(sources []string) (string, []any) {
	args := make([]any, len(sources))
	ph := make([]string, len(sources))
	for i, s := range sources {
		ph[i] = "?"
		args[i] = s
	}
	return "v.id IN (SELECT vacancy_id FROM vacancy_source WHERE source IN (" + strings.Join(ph, ",") + "))", args
}

const liveOwnKeys = `SELECT key FROM source WHERE account=? AND removed_at IS NULL`

const removedOwnKeys = `SELECT key FROM source WHERE account=? AND removed_at IS NOT NULL`

func SeenBy(account int64) (string, []any) {
	return `(EXISTS (SELECT 1 FROM vacancy_source WHERE vacancy_id=v.id AND source IN (` + liveOwnKeys + `))` +
		` OR (v.own_sources_only=0 AND (NOT EXISTS (SELECT 1 FROM vacancy_source WHERE vacancy_id=v.id)` +
		` OR EXISTS (SELECT 1 FROM vacancy_source WHERE vacancy_id=v.id AND source NOT IN (` + removedOwnKeys + `)))))`, []any{account, account}
}

func OwnSource(account int64) (string, []any) {
	return `vs.source IN (` + liveOwnKeys + `)`, []any{account}
}

func LiveVacancyID(ctx context.Context, database *db.DB, id int64) (int64, bool, error) {
	var live int64
	err := database.QueryRowContext(ctx,
		`SELECT id FROM vacancy WHERE id=COALESCE((SELECT new_id FROM vacancy_alias WHERE old_id=?),?)`,
		id, id).Scan(&live)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("catalog: live vacancy id: %w", err)
	}
	return live, true, nil
}

func VacancyRows(ctx context.Context, database *db.DB, upTo int64) (last int64, all, old string, err error) {
	err = database.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(id), 0), COALESCE(group_concat(r, char(30)), ''), COALESCE(group_concat(CASE WHEN id <= ? THEN r END, char(30)), '')
		 FROM (SELECT id, id||char(31)||version||char(31)||title||char(31)||tags AS r FROM vacancy ORDER BY id)`, upTo).Scan(&last, &all, &old)
	if err != nil {
		return 0, "", "", fmt.Errorf("catalog: vacancy rows: %w", err)
	}
	return last, all, old, nil
}

func SearchIndexMark(ctx context.Context, database *db.DB) ([]byte, error) {
	var mark []byte
	if err := database.QueryRowContext(ctx, `SELECT block FROM vacancy_fts_data WHERE id = 10`).Scan(&mark); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("catalog: search index mark: %w", err)
	}
	return mark, nil
}

func VacancySources(ctx context.Context, database *db.DB, account, id int64) ([]string, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT source FROM vacancy_source WHERE vacancy_id=? AND (source IN (`+liveOwnKeys+`)
		 OR source NOT IN (SELECT key FROM source WHERE account IS NOT NULL)) ORDER BY rowid`, id, account)
	if err != nil {
		return nil, fmt.Errorf("catalog: vacancy sources: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var src string
		if err := rows.Scan(&src); err != nil {
			return nil, fmt.Errorf("catalog: vacancy sources scan: %w", err)
		}
		out = append(out, src)
	}
	return out, rows.Err()
}

func Listed(ctx context.Context, database *db.DB, id int64) (bool, error) {
	var unlisted bool
	if err := database.QueryRowContext(ctx, `SELECT `+VacancyUnlisted+` FROM vacancy v WHERE v.id=?`, id).Scan(&unlisted); err != nil {
		return false, fmt.Errorf("catalog: listed: %w", err)
	}
	return !unlisted, nil
}
