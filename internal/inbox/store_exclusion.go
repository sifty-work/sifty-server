package inbox

import (
	"context"
	"fmt"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
)

const exclInner = `(e.kind='word' AND (instr(lower(title),e.norm)>0 OR (company!='' AND instr(lower(company),e.norm)>0)))
		OR (e.kind='company' AND (
			substr(identity,1,instr(identity,'|')-1)=e.norm
			OR (apply_url!='' AND instr(apply_url,'.greenhouse.io/'||lower(e.value)||'/jobs/')>0)
		))`

const NotExcluded = `((SELECT count(DISTINCT e.account) FROM exclusion e WHERE e.profile_id=0 AND e.account IN (` + auth.ActiveAccountIDs + `) AND (` + exclInner + `)) < max(1, (` + auth.ActiveAccountCount + `)))`

const notExcludedBy = `NOT EXISTS (SELECT 1 FROM exclusion e WHERE e.account=? AND e.profile_id=0 AND (` + exclInner + `))`

const notExcludedFor = `NOT EXISTS (SELECT 1 FROM exclusion e ` + candidate.JoinProfileAsP + ` WHERE e.account=p.account AND (e.profile_id=0 OR e.profile_id=p.id) AND (` + exclInner + `))`

func queryExclusions(ctx context.Context, database *db.DB, account, profileID int64) ([]exclRow, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT id,kind,value FROM exclusion WHERE account=? AND profile_id=? ORDER BY id DESC`,
		account, profileID)
	if err != nil {
		return nil, fmt.Errorf("inbox: list exclusions: %w", err)
	}
	defer rows.Close()
	var out []exclRow
	for rows.Next() {
		var r exclRow
		if err := rows.Scan(&r.id, &r.kind, &r.value); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func insertExclusion(ctx context.Context, database *db.DB, account int64, kind, value, norm string, profileID int64) error {
	_, err := database.ExecContext(ctx,
		`INSERT OR IGNORE INTO exclusion (account,kind,value,norm,profile_id,created) VALUES (?,?,?,?,?,?)`,
		account, kind, value, norm, profileID, time.Now().UTC().Format(time.RFC3339))
	if err != nil {
		return fmt.Errorf("inbox: add exclusion: %w", err)
	}
	return nil
}

func deleteExclusion(ctx context.Context, database *db.DB, account, id int64) error {
	if _, err := database.ExecContext(ctx, `DELETE FROM exclusion WHERE id=? AND account=?`, id, account); err != nil {
		return fmt.Errorf("inbox: remove exclusion: %w", err)
	}
	return nil
}

func previewExclusion(ctx context.Context, database *db.DB, account int64, kind, value, norm string) (before, after int, err error) {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("inbox: preview: begin tx: %w", err)
	}
	defer tx.Rollback()

	if before, err = catalog.CountUnexcluded(ctx, tx, notExcludedBy, account); err != nil {
		return 0, 0, fmt.Errorf("inbox: preview: count before: %w", err)
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO exclusion (account,kind,value,norm,profile_id,created) VALUES (?,?,?,?,0,'preview')`,
		account, kind, value, norm); err != nil {
		return 0, 0, fmt.Errorf("inbox: preview: insert: %w", err)
	}
	if after, err = catalog.CountUnexcluded(ctx, tx, notExcludedBy, account); err != nil {
		return 0, 0, fmt.Errorf("inbox: preview: count after: %w", err)
	}
	return before, after, nil
}
