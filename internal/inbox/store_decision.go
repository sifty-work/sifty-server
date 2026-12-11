package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
)

type decisionWrite struct {
	profile, vacancy int64
	from, to, reason string
	reasons          any
	signals          any
	outcome          any
	at               string
}

func decisionStateOf(ctx context.Context, database *db.DB, profileID, vacancyID int64) (stage string, unlisted bool, company string, err error) {
	err = database.QueryRowContext(ctx,
		`SELECT COALESCE(d.stage,'inbox'), `+catalog.VacancyUnlisted+`, v.company FROM `+catalog.Vacancies+` LEFT JOIN decision d ON d.vacancy=v.id AND d.profile=? WHERE v.id=?`,
		profileID, vacancyID).Scan(&stage, &unlisted, &company)
	if err == sql.ErrNoRows {
		return "", false, "", apperr.NotFound{Message: "Role not found."}
	}
	if err != nil {
		return "", false, "", fmt.Errorf("inbox: decision: load stage: %w", err)
	}
	return stage, unlisted, company, nil
}

func confirmApplication(ctx context.Context, database *db.DB, vacancyID, profileID int64, applied bool) error {
	if _, err := database.ExecContext(ctx, `UPDATE application SET on_fill=0 WHERE vacancy=? AND profile=? AND ?`, vacancyID, profileID, applied); err != nil {
		return fmt.Errorf("inbox: decision: confirm: %w", err)
	}
	return nil
}

func saveDecision(ctx context.Context, database *db.DB, d decisionWrite) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("inbox: decision: begin tx: %w", err)
	}
	defer tx.Rollback()

	switch d.to {
	case "inbox":
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM decision WHERE profile=? AND vacancy=?`, d.profile, d.vacancy); err != nil {
			return fmt.Errorf("inbox: decision: delete: %w", err)
		}
	default:
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO decision (profile, vacancy, stage, reason, reasons, signals, outcome, decided_at) VALUES (?,?,?,?,?,?,?,?)`,
			d.profile, d.vacancy, d.to, d.reason, d.reasons, d.signals, d.outcome, d.at); err != nil {
			return fmt.Errorf("inbox: decision: upsert: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM application WHERE vacancy=? AND profile=? AND on_fill=1 AND ?`, d.vacancy, d.profile, d.from == "applied"); err != nil {
			return fmt.Errorf("inbox: decision: erase fill: %w", err)
		}
		if d.to == "applied" {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO application (vacancy, applied_at, profile, profile_name) SELECT ?,?,id,name FROM (`+candidate.ProfileNames+`) WHERE id=?`,
				d.vacancy, d.at, d.profile); err != nil {
				return fmt.Errorf("inbox: decision: application: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("inbox: decision: commit: %w", err)
	}
	return nil
}

func companyDismissals(ctx context.Context, database *db.DB, profileID int64, cond string, args []any) (int, error) {
	var n int
	err := database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM decision d JOIN `+catalog.Vacancies+` ON v.id=d.vacancy
		WHERE d.profile=? AND d.stage='dismissed' AND `+cond+`
		AND EXISTS (SELECT 1 FROM json_each(d.reasons) WHERE value='company')`,
		append([]any{profileID}, args...)...).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("inbox: company dismissals: %w", err)
	}
	return n, nil
}

func markSeen(ctx context.Context, database *db.DB, account, vacancyID int64) error {
	_, err := database.ExecContext(ctx,
		`INSERT OR IGNORE INTO vacancy_seen (account, vacancy, seen_at) VALUES (?, ?, ?)`,
		account, vacancyID, time.Now().UTC().Format(time.RFC3339))
	return err
}

func hasDecision(ctx context.Context, database *db.DB, vacancyID, profileID int64) (bool, error) {
	var n int
	if err := database.QueryRowContext(ctx,
		`SELECT count(*) FROM decision WHERE vacancy=? AND profile=?`, vacancyID, profileID).Scan(&n); err != nil {
		return false, fmt.Errorf("inbox: decision: exists: %w", err)
	}
	return n > 0, nil
}

func storedStage(ctx context.Context, database *db.DB, profileID, vacancyID int64) (string, bool, error) {
	var stage string
	err := database.QueryRowContext(ctx, `SELECT stage FROM decision WHERE profile=? AND vacancy=?`, profileID, vacancyID).Scan(&stage)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("inbox: check retry: %w", err)
	}
	return stage, true, nil
}

func eachShortlisted(ctx context.Context, database *db.DB, each func(profile, vacancy, account int64) error) error {
	rows, err := database.QueryContext(ctx, `SELECT d.profile, d.vacancy, p.account FROM decision d `+candidate.JoinDecisionProfileAsP+` WHERE d.stage=? AND p.account IS NOT NULL`, StageShortlist)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p, v, account int64
		if err := rows.Scan(&p, &v, &account); err != nil {
			return err
		}
		if err := each(p, v, account); err != nil {
			return err
		}
	}
	return rows.Err()
}
