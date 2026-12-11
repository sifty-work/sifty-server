package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Tx interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

type AccountOwners interface {
	ProfileIDs(ctx context.Context, tx Tx, account int64) ([]int64, error)
	DocumentIDs(ctx context.Context, tx Tx, account int64) ([]int64, error)
	DeleteApplications(ctx context.Context, tx Tx, profiles []int64) error
}

type RowReader interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func AccountExists(ctx context.Context, q RowReader, id int64) (bool, error) {
	var exists bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account WHERE id = ?)`, id).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func Setting(ctx context.Context, q RowReader, account int64, key string) (string, bool, error) {
	var value string
	err := q.QueryRowContext(ctx, `SELECT value FROM account_setting WHERE account=? AND key=?`, account, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("auth: load setting %s: %w", key, err)
	}
	return value, true, nil
}

func SetSetting(ctx context.Context, x Execer, account int64, key, value string) error {
	if _, err := x.ExecContext(ctx, `INSERT OR REPLACE INTO account_setting (account, key, value) VALUES (?, ?, ?)`, account, key, value); err != nil {
		return fmt.Errorf("auth: save setting %s: %w", key, err)
	}
	return nil
}
