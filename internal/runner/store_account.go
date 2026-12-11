package runner

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
)

type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func idList(ids []int64) (string, error) {
	if ids == nil {
		ids = []int64{}
	}
	b, err := json.Marshal(ids)
	return string(b), err
}

func DeleteAccountJobs(ctx context.Context, x Execer, account int64, profiles, documents []int64) error {
	profileList, err := idList(profiles)
	if err != nil {
		return fmt.Errorf("runner: delete account jobs: %w", err)
	}
	documentList, err := idList(documents)
	if err != nil {
		return fmt.Errorf("runner: delete account jobs: %w", err)
	}
	if _, err := x.ExecContext(ctx, `DELETE FROM job WHERE subject LIKE ?1 || ':%' OR kind = 'classify_facts' AND subject = CAST(?1 AS TEXT)
			OR kind = 'shortlist_check' AND CAST(substr(subject, 1, instr(subject, '/') - 1) AS INTEGER) IN (SELECT value FROM json_each(?2))
			OR kind = 'analyze_document' AND CAST(subject AS INTEGER) IN (SELECT value FROM json_each(?3))`, account, profileList, documentList); err != nil {
		return fmt.Errorf("runner: delete account jobs: %w", err)
	}
	return nil
}

const QueuedJobOfKindForDocument = `EXISTS (SELECT 1 FROM job j WHERE j.kind=? AND j.subject=CAST(document.id AS TEXT) AND j.state='queued')`

func ClearParams(ctx context.Context, x Execer, kind, subject string) error {
	if _, err := x.ExecContext(ctx, `UPDATE job SET params=NULL WHERE kind=? AND subject=?`, kind, subject); err != nil {
		return fmt.Errorf("runner: clear %s job params: %w", kind, err)
	}
	return nil
}
