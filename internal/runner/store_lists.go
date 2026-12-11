package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/sifty-works/sifty-server/internal/db"
)

type WaitingJob struct {
	ID      int64
	Kind    string
	Subject string
}

func Waiting(ctx context.Context, database *db.DB, kinds ...string) ([]WaitingJob, error) {
	args := make([]any, len(kinds))
	for i, k := range kinds {
		args[i] = k
	}
	rows, err := database.QueryContext(ctx,
		`SELECT id, kind, subject FROM job WHERE kind IN (`+strings.TrimSuffix(strings.Repeat("?,", len(kinds)), ",")+`) AND state IN ('queued','running')
		 ORDER BY (state='running') DESC, priority DESC, created ASC, id ASC`, args...)
	if err != nil {
		return nil, fmt.Errorf("runner: waiting jobs: %w", err)
	}
	defer rows.Close()
	var out []WaitingJob
	for rows.Next() {
		var j WaitingJob
		if err := rows.Scan(&j.ID, &j.Kind, &j.Subject); err != nil {
			return nil, fmt.Errorf("runner: scan waiting jobs: %w", err)
		}
		out = append(out, j)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("runner: waiting jobs: %w", err)
	}
	return out, nil
}

func LatestID(ctx context.Context, database *db.DB, kind, subject string) (id int64, state, failure string, err error) {
	err = database.QueryRowContext(ctx,
		`SELECT id, state, error FROM job WHERE kind=? AND subject=? ORDER BY id DESC LIMIT 1`, kind, subject).Scan(&id, &state, &failure)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, "", "", nil
	}
	if err != nil {
		return 0, "", "", fmt.Errorf("runner: latest %s job: %w", kind, err)
	}
	return id, state, failure, nil
}
