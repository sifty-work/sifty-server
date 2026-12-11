package db

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

var SharedTables = []string{
	"vacancy",
	"vacancy_fts",
	"vacancy_source",
	"vacancy_alias",
	"tombstone",
	"fact",
	"reader_cache",
	"employer_page",
	"domain_block",
	"exchange_rate",
	"feature_flag",
}

var untouchedTables = map[string]bool{
	"sqlite_schema":      true,
	"sqlite_master":      true,
	"sqlite_temp_schema": true,
	"sqlite_temp_master": true,
}

func CopyShared(path, dst string) error {
	d, err := Open(path, Migrations)
	if err != nil {
		return err
	}
	defer d.Close()

	ctx := context.Background()
	conn, err := d.Conn(ctx)
	if err != nil {
		return fmt.Errorf("db: taking a connection to %s: %w", path, err)
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, "PRAGMA foreign_keys=OFF"); err != nil {
		return fmt.Errorf("db: switching off foreign keys in %s: %w", path, err)
	}
	if err := emptyPersonalTables(ctx, conn); err != nil {
		return fmt.Errorf("db: emptying %s: %w", path, err)
	}
	if err := vacuumInto(conn, dst); err != nil {
		return fmt.Errorf("db: copying %s to %s: %w", path, dst, err)
	}
	return nil
}

func emptyPersonalTables(ctx context.Context, conn *sql.Conn) error {
	shared := make(map[string]bool, len(SharedTables))
	for _, name := range SharedTables {
		shared[name] = true
	}

	rows, err := conn.QueryContext(ctx, "PRAGMA table_list")
	if err != nil {
		return fmt.Errorf("listing tables: %w", err)
	}
	var emptied []string
	hasSequence := false
	for rows.Next() {
		var schema, name, kind string
		var columns, withoutRowID, strict int
		if err := rows.Scan(&schema, &name, &kind, &columns, &withoutRowID, &strict); err != nil {
			rows.Close()
			return fmt.Errorf("listing tables: %w", err)
		}
		if schema != "main" || (kind != "table" && kind != "virtual") {
			continue
		}
		if name == "sqlite_sequence" {
			hasSequence = true
			continue
		}
		if shared[name] || untouchedTables[name] {
			continue
		}
		emptied = append(emptied, name)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return fmt.Errorf("listing tables: %w", err)
	}

	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	defer tx.Rollback()
	for _, name := range emptied {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+quoteIdentifier(name)); err != nil {
			return fmt.Errorf("table %s: %w", name, err)
		}
	}

	if hasSequence {
		marks := strings.TrimSuffix(strings.Repeat("?,", len(SharedTables)), ",")
		args := make([]any, len(SharedTables))
		for i, name := range SharedTables {
			args[i] = name
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM sqlite_sequence WHERE name NOT IN ("+marks+")", args...); err != nil {
			return fmt.Errorf("table sqlite_sequence: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("committing: %w", err)
	}
	return nil
}

func quoteIdentifier(name string) string {
	return `"` + strings.ReplaceAll(name, `"`, `""`) + `"`
}
