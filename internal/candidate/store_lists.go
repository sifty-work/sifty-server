package candidate

import (
	"context"

	"github.com/sifty-works/sifty-server/internal/apperr"
)

const AccountProfileIDsSQL = `SELECT id FROM profile WHERE account=?`

const ProfileNames = `SELECT id, json_extract(data,'$.name') AS name FROM profile`

const JoinDecisionProfileAsP = `JOIN profile p ON p.id = d.profile`

func OwnProfileID(ctx context.Context, q rower, account, id int64) (int64, error) {
	var found int64
	err := lookup(q.QueryRowContext(ctx, `SELECT id FROM profile WHERE id=? AND account=?`, id, account).Scan(&found),
		"resolve profile", apperr.NotFound{Message: "Profile not found."})
	return found, err
}
