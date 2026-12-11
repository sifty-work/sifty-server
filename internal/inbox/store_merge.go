package inbox

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

const VacancyHasNoApplication = `NOT EXISTS (SELECT 1 FROM application WHERE vacancy = vacancy.id)`

const VacancyHasNoDecision = `NOT EXISTS (SELECT 1 FROM decision WHERE vacancy = vacancy.id)`

type vacancyMover interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func vacancyMoveArgs(keep int64, from []int64) (string, []any) {
	ph := strings.Repeat("?,", len(from))
	args := make([]any, len(from)+1)
	args[0] = keep
	for i, id := range from {
		args[i+1] = id
	}
	return ph[:len(ph)-1], args
}

func MoveDecisions(ctx context.Context, x vacancyMover, keep int64, from []int64) error {
	if len(from) == 0 {
		return nil
	}
	ph, args := vacancyMoveArgs(keep, from)
	if _, err := x.ExecContext(ctx, `INSERT OR REPLACE INTO decision (profile, vacancy, stage, reason, decided_at)
		SELECT profile, ?, stage, reason, decided_at FROM (
			SELECT *, row_number() OVER (PARTITION BY profile ORDER BY
				CASE stage WHEN 'applied' THEN 3 WHEN 'shortlist' THEN 2 ELSE 1 END DESC,
				decided_at DESC) AS rn
			FROM decision WHERE vacancy IN (`+ph+`)) WHERE rn=1`,
		args...); err != nil {
		return fmt.Errorf("inbox: move decisions: %w", err)
	}
	return nil
}

func MoveApplications(ctx context.Context, x vacancyMover, keep int64, from []int64) error {
	if len(from) == 0 {
		return nil
	}
	ph, args := vacancyMoveArgs(keep, from)
	if _, err := x.ExecContext(ctx,
		`UPDATE application SET vacancy=? WHERE vacancy IN (`+ph+`)`,
		args...); err != nil {
		return fmt.Errorf("inbox: move applications: %w", err)
	}
	return nil
}

func MoveReadMarks(ctx context.Context, x vacancyMover, keep, from int64) error {
	if _, err := x.ExecContext(ctx,
		`INSERT OR IGNORE INTO vacancy_seen (account, vacancy, seen_at) SELECT account, ?, seen_at FROM vacancy_seen WHERE vacancy = ?`,
		keep, from); err != nil {
		return fmt.Errorf("inbox: move read marks: %w", err)
	}
	return nil
}
