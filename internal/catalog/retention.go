package catalog

import (
	"context"
	"fmt"
	"time"
)

func (c *Catalog) Removable(ctx context.Context, expiredBefore, olderThan time.Time) ([]int64, error) {
	age := ""
	if !olderThan.IsZero() {
		age = olderThan.UTC().Format(time.RFC3339)
	}
	ids, err := c.db.IDs(ctx, `
		SELECT id FROM vacancy
		WHERE NOT EXISTS (SELECT 1 FROM application WHERE vacancy = vacancy.id)
		  AND ((expires_at != '' AND expires_at < ?)
		    OR (? != '' AND NOT EXISTS (SELECT 1 FROM decision WHERE vacancy = vacancy.id)
		        AND COALESCE(NULLIF(published_at, ''), first_seen) < ?))
		ORDER BY id`,
		expiredBefore.UTC().Format(time.RFC3339), age, age)
	if err != nil {
		return nil, fmt.Errorf("catalog: removable: %w", err)
	}
	return ids, nil
}
