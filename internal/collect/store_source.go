package collect

import (
	"context"
	"fmt"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
)

type sourceRow struct {
	key, name, url string
	enabled        bool
}

func (c *Collector) ownSources(ctx context.Context, account int64) ([]sourceRow, error) {
	rows, err := c.db.QueryContext(ctx, `SELECT key, name, url, enabled FROM source WHERE account=? AND removed_at IS NULL ORDER BY id`, account)
	if err != nil {
		return nil, fmt.Errorf("collect: own sources: %w", err)
	}
	defer rows.Close()
	var out []sourceRow
	for rows.Next() {
		var s sourceRow
		if err := rows.Scan(&s.key, &s.name, &s.url, &s.enabled); err != nil {
			return nil, fmt.Errorf("collect: own sources scan: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (c *Collector) addOwnSource(ctx context.Context, account int64, s sourceRow) error {
	_, err := c.db.ExecContext(ctx, `INSERT INTO source (account, key, name, url, enabled, added_at) VALUES (?, ?, ?, ?, 1, ?)
		ON CONFLICT (account, key) DO UPDATE SET name=excluded.name, url=excluded.url, enabled=1, added_at=excluded.added_at, removed_at=NULL`,
		account, s.key, s.name, s.url, c.now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("collect: add source: %w", err)
	}
	return nil
}

func (c *Collector) switchOwnSource(ctx context.Context, account int64, key string, on bool) (bool, error) {
	res, err := c.db.ExecContext(ctx, `UPDATE source SET enabled=? WHERE account=? AND key=? AND removed_at IS NULL`, on, account, key)
	if err != nil {
		return false, fmt.Errorf("collect: switch source: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (c *Collector) removeOwnSource(ctx context.Context, account int64, key string) (bool, error) {
	res, err := c.db.ExecContext(ctx, `UPDATE source SET removed_at=? WHERE account=? AND key=? AND removed_at IS NULL`, c.now().UTC().Format(time.RFC3339), account, key)
	if err != nil {
		return false, fmt.Errorf("collect: remove source: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

func (c *Collector) runSources(ctx context.Context) ([]sourceRow, error) {
	signedIn, args := auth.SignedInAccountIDs(c.now())
	rows, err := c.db.QueryContext(ctx, `SELECT key, MAX(name), MIN(url) FROM source
		WHERE enabled=1 AND removed_at IS NULL AND account IN (`+signedIn+`)
		GROUP BY key ORDER BY MIN(id)`, args...)
	if err != nil {
		return nil, fmt.Errorf("collect: run sources: %w", err)
	}
	defer rows.Close()
	var out []sourceRow
	for rows.Next() {
		s := sourceRow{enabled: true}
		if err := rows.Scan(&s.key, &s.name, &s.url); err != nil {
			return nil, fmt.Errorf("collect: run sources scan: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func storeMoved(ctx context.Context, database *db.DB, at time.Time, accounts []auth.Account, kept []sourceRow) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("collect: move sources: %w", err)
	}
	defer tx.Rollback()
	stamp := at.UTC().Format(time.RFC3339)
	for _, s := range kept {
		if _, err := tx.ExecContext(ctx, `INSERT INTO source (account, key, name, url, enabled, added_at) SELECT NULL, ?, ?, ?, 0, ?
			WHERE NOT EXISTS (SELECT 1 FROM source WHERE account IS NULL AND key=?)`, s.key, s.name, s.url, stamp, s.key); err != nil {
			return fmt.Errorf("collect: move starter source: %w", err)
		}
		for _, a := range accounts {
			if _, err := tx.ExecContext(ctx, `INSERT INTO source (account, key, name, url, enabled, added_at) VALUES (?, ?, ?, ?, ?, ?)
				ON CONFLICT (account, key) DO NOTHING`, a.ID, s.key, s.name, s.url, a.Admin && s.enabled, stamp); err != nil {
				return fmt.Errorf("collect: move source: %w", err)
			}
		}
	}
	return tx.Commit()
}
