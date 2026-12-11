package catalog

import (
	"context"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/db"
)

const VacancyExists = `EXISTS (SELECT 1 FROM vacancy WHERE id=?)`

const ListedColumns = `v.id, v.version, v.title, v.location, v.tags, v.source_fields`

const VacancyLabel = `v.title || ' · ' || v.company`

type VacancyHead struct {
	ID, Version                                      int64
	Title, Location, TagsJSON, FieldsJSON, TextState string
}

func VacancyHeads(ctx context.Context, database *db.DB, after int64, limit int) ([]VacancyHead, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT `+ListedColumns+`, v.text_state
		 FROM vacancy v WHERE v.id>? ORDER BY v.id LIMIT ?`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("catalog: vacancy heads: %w", err)
	}
	defer rows.Close()
	var out []VacancyHead
	for rows.Next() {
		var h VacancyHead
		if err := rows.Scan(&h.ID, &h.Version, &h.Title, &h.Location, &h.TagsJSON, &h.FieldsJSON, &h.TextState); err != nil {
			return nil, fmt.Errorf("catalog: vacancy heads: scan: %w", err)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}
