package candidate

import (
	"context"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/db"
)

const ProfileExists = `EXISTS (SELECT 1 FROM profile WHERE id=?)`

func ProfileIDs(ctx context.Context, database *db.DB) ([]int64, error) {
	ids, err := database.IDs(ctx, `SELECT id FROM profile ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("candidate: profiles: %w", err)
	}
	return ids, nil
}
