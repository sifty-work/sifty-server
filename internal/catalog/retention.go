package catalog

import (
	"context"
	"errors"
	"fmt"
	"time"
)

func (c *Catalog) Removable(ctx context.Context, expiredBefore, olderThan time.Time) ([]int64, error) {
	cl := c.owners.Clauses()
	if cl.VacancyHasNoApplication == "" || cl.VacancyHasNoDecision == "" {
		return nil, errors.New("catalog: removable: no clause for applications and decisions")
	}
	age := ""
	if !olderThan.IsZero() {
		age = olderThan.UTC().Format(time.RFC3339)
	}
	ids, err := c.db.IDs(ctx, `
		SELECT id FROM vacancy
		WHERE `+cl.VacancyHasNoApplication+`
		  AND ((expires_at != '' AND expires_at < ?)
		    OR (? != '' AND `+cl.VacancyHasNoDecision+`
		        AND COALESCE(NULLIF(published_at, ''), first_seen) < ?))
		ORDER BY id`,
		expiredBefore.UTC().Format(time.RFC3339), age, age)
	if err != nil {
		return nil, fmt.Errorf("catalog: removable: %w", err)
	}
	return ids, nil
}
