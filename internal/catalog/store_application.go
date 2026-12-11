package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/db"
)

type VacancyLinks struct {
	ID                            int64
	Title, Company, URL, ApplyURL string
}

func VacancyLinksOf(ctx context.Context, database *db.DB, id int64) (VacancyLinks, bool, error) {
	var v VacancyLinks
	err := database.QueryRowContext(ctx, `SELECT id, title, company, url, apply_url FROM vacancy WHERE id=?`, id).
		Scan(&v.ID, &v.Title, &v.Company, &v.URL, &v.ApplyURL)
	if errors.Is(err, sql.ErrNoRows) {
		return VacancyLinks{}, false, nil
	}
	if err != nil {
		return VacancyLinks{}, false, fmt.Errorf("catalog: vacancy links: %w", err)
	}
	return v, true, nil
}

type AddressHit struct {
	ID             int64
	Title, Company string
	Address        string
}

func AddressHits(ctx context.Context, database *db.DB, host, path string) ([]AddressHit, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT v.id, v.title, v.company, a.value FROM vacancy v, json_each(json_array(v.url, v.apply_url)) a
		 WHERE instr(a.value, ?)>0 OR instr(a.value, ?)>0 ORDER BY v.id DESC`, host, path)
	if err != nil {
		return nil, fmt.Errorf("catalog: address hits: %w", err)
	}
	defer rows.Close()
	var out []AddressHit
	for rows.Next() {
		var h AddressHit
		if err := rows.Scan(&h.ID, &h.Title, &h.Company, &h.Address); err != nil {
			return nil, fmt.Errorf("catalog: address hits: scan: %w", err)
		}
		out = append(out, h)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("catalog: address hits: %w", err)
	}
	return out, nil
}

func VacancyVersion(ctx context.Context, database *db.DB, id int64) (int64, bool, error) {
	var version int64
	err := database.QueryRowContext(ctx, `SELECT version FROM vacancy WHERE id=?`, id).Scan(&version)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("catalog: vacancy version: %w", err)
	}
	return version, true, nil
}
