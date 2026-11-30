package formread

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
)

const versionLimit = 5

type Version struct {
	Values []string `json:"values"`
	Source string   `json:"source"`
	Basis
}

type queryer interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func versionsByKey(ctx context.Context, q queryer, form int64) (map[string][]Version, error) {
	rows, err := q.QueryContext(ctx, `SELECT key, answer, source, asks, sources FROM answer_version WHERE form=? ORDER BY position`, form)
	if err != nil {
		return nil, fmt.Errorf("formread: versions: %w", err)
	}
	defer rows.Close()
	out := map[string][]Version{}
	for rows.Next() {
		var v Version
		var key, answer, asks, sources string
		if err := rows.Scan(&key, &answer, &v.Source, &asks, &sources); err != nil {
			return nil, fmt.Errorf("formread: versions: %w", err)
		}
		if err := errors.Join(json.Unmarshal([]byte(answer), &v.Values), json.Unmarshal([]byte(asks), &v.Asks), json.Unmarshal([]byte(sources), &v.Sources)); err != nil {
			return nil, fmt.Errorf("formread: versions: %w", err)
		}
		out[key] = append(out[key], v)
	}
	return out, rows.Err()
}

func attachVersions(ctx context.Context, database *db.DB, form int64, fields []Field) error {
	versions, err := versionsByKey(ctx, database, form)
	if err != nil {
		return err
	}
	for i := range fields {
		f := &fields[i]
		f.Versions = append([]Version{}, versions[f.ID]...)
		f.Version = currentVersion(*f, f.Versions)
	}
	return nil
}

func currentVersion(f Field, versions []Version) int {
	return slices.IndexFunc(versions, func(v Version) bool { return v.Source == f.Source && slices.Equal(v.Values, f.Values) })
}

func appendVersion(ctx context.Context, tx *sql.Tx, form int64, key, answer, source string, basis Basis) error {
	if answer == "[]" || source == "" {
		return nil
	}
	var position int
	var last, lastSource string
	err := tx.QueryRowContext(ctx, `SELECT position, answer, source FROM answer_version WHERE form=? AND key=? ORDER BY position DESC LIMIT 1`, form, key).Scan(&position, &last, &lastSource)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	if err == nil && last == answer && lastSource == source {
		return nil
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO answer_version (form, key, position, answer, source, asks, sources, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))`,
		form, key, position+1, answer, source, encode(basis.Asks), encode(basis.Sources)); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM answer_version WHERE form=? AND key=? AND position<=?`, form, key, position+1-versionLimit)
	return err
}

func SwitchVersion(ctx context.Context, database *db.DB, account, vacancy int64, key string, index int, revision int64) (Version, error) {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return Version{}, err
	}
	defer tx.Rollback()
	form, err := formID(ctx, tx, account, vacancy)
	if err != nil {
		return Version{}, err
	}
	all, err := versionsByKey(ctx, tx, form)
	if err != nil {
		return Version{}, err
	}
	versions := all[key]
	if index < 0 || index >= len(versions) {
		return Version{}, apperr.NotFound{Message: "This version does not exist."}
	}
	v := versions[index]
	if err := edit(ctx, tx, form, key, encode(v.Values), v.Source, encode(v.Asks), encode(v.Sources), revision); err != nil {
		return Version{}, err
	}
	return v, tx.Commit()
}
