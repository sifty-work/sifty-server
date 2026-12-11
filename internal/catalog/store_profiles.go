package catalog

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TextMatch(match string, after int64) (string, []any) {
	return `v.id IN (SELECT rowid FROM vacancy_fts WHERE vacancy_fts MATCH ? AND rowid > ?)`, []any{match, after}
}

func VacancyTitles(ctx context.Context, database *db.DB, ids []int64) (map[int64]string, error) {
	list, err := json.Marshal(ids)
	if err != nil {
		return nil, fmt.Errorf("catalog: vacancy titles: %w", err)
	}
	rows, err := database.QueryContext(ctx, `SELECT id, title FROM vacancy WHERE id IN (SELECT value FROM json_each(?))`, string(list))
	if err != nil {
		return nil, fmt.Errorf("catalog: vacancy titles: %w", err)
	}
	defer rows.Close()
	titles := map[int64]string{}
	for rows.Next() {
		var id int64
		var title string
		if err := rows.Scan(&id, &title); err != nil {
			return nil, fmt.Errorf("catalog: scan vacancy titles: %w", err)
		}
		titles[id] = title
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: vacancy titles: %w", err)
	}
	return titles, nil
}

func CurrentVacancyID(ctx context.Context, database *db.DB, id int64) (int64, error) {
	var current int64
	if err := database.QueryRowContext(ctx, `SELECT COALESCE((SELECT new_id FROM vacancy_alias WHERE old_id=?), ?)`, id, id).Scan(&current); err != nil {
		return 0, fmt.Errorf("catalog: current vacancy id: %w", err)
	}
	return current, nil
}
