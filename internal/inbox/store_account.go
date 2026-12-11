package inbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type AccountExecer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func DeleteProfileApplications(ctx context.Context, x AccountExecer, profiles []int64) error {
	if profiles == nil {
		profiles = []int64{}
	}
	list, err := json.Marshal(profiles)
	if err != nil {
		return fmt.Errorf("inbox: delete profile applications: %w", err)
	}
	if _, err := x.ExecContext(ctx, `DELETE FROM application WHERE profile IN (SELECT value FROM json_each(?))`, string(list)); err != nil {
		return fmt.Errorf("inbox: delete profile applications: %w", err)
	}
	return nil
}

func DeleteProfileExclusions(ctx context.Context, x AccountExecer, account, profile int64) error {
	if _, err := x.ExecContext(ctx, `DELETE FROM exclusion WHERE profile_id=? AND account=?`, profile, account); err != nil {
		return fmt.Errorf("inbox: delete profile exclusions: %w", err)
	}
	return nil
}
