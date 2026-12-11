package runner

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/db"
)

func LatestState(ctx context.Context, database *db.DB, kind, subject string) (state, updated string, found bool, err error) {
	err = database.QueryRowContext(ctx,
		`SELECT state, updated FROM job WHERE kind=? AND subject=? ORDER BY id DESC LIMIT 1`, kind, subject).Scan(&state, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, fmt.Errorf("runner: latest %s job state: %w", kind, err)
	}
	return state, updated, true, nil
}

const JobOfKindForVacancyAsS = `EXISTS (SELECT 1 FROM job j WHERE j.kind=? AND (j.subject=CAST(s.vacancy AS TEXT) OR j.subject LIKE '%:'||s.vacancy))`
