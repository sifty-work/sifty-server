package reader

import (
	"context"
	"database/sql"
)

func Total(ctx context.Context, db *sql.DB) (int, error) {
	var n int
	err := db.QueryRowContext(ctx, `SELECT count(*) FROM note`).Scan(&n)
	return n, err
}
