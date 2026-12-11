package keeper

import (
	"context"
	"database/sql"
)

func Add(ctx context.Context, db *sql.DB, body string) error {
	_, err := db.ExecContext(ctx, `INSERT INTO note (body) VALUES (?)`, body)
	return err
}

func Count(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM note`).Scan(&n)
	return n, err
}
