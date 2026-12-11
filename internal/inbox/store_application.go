package inbox

import (
	"context"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/db"
)

const FirstShortlistsAsS = `(SELECT p.account AS account, d.vacancy AS vacancy, MIN(d.decided_at) AS decided_at FROM decision d ` + candidate.JoinDecisionProfileAsP + ` WHERE d.stage='shortlist' GROUP BY d.vacancy) s`

func ShortlistingAccounts(ctx context.Context, database *db.DB, vacancy int64) ([]int64, error) {
	ids, err := database.IDs(ctx,
		`SELECT DISTINCT p.account FROM decision d `+candidate.JoinDecisionProfileAsP+` WHERE d.vacancy=? AND d.stage='shortlist' AND p.account IS NOT NULL ORDER BY p.account`, vacancy)
	if err != nil {
		return nil, fmt.Errorf("inbox: shortlisting accounts: %w", err)
	}
	return ids, nil
}

func HasConfirmedApplication(ctx context.Context, database *db.DB, account, vacancy int64) (bool, error) {
	var found bool
	err := database.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM application WHERE vacancy=? AND profile IN (`+candidate.AccountProfileIDsSQL+`) AND on_fill=0)`,
		vacancy, account).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("inbox: confirmed application: %w", err)
	}
	return found, nil
}
