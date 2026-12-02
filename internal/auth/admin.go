package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"strconv"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
)

const (
	alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	ownText  = "You cannot disable or delete your own account."
)

type Account struct {
	ID          int64  `json:"id"`
	Login       string `json:"login"`
	Email       string `json:"email"`
	Admin       bool   `json:"admin"`
	Disabled    bool   `json:"disabled"`
	Models      bool   `json:"models"`
	CreatedAt   string `json:"createdAt"`
	LastSignIn  string `json:"lastSignIn"`
	You         bool   `json:"you"`
	RequestedAt string `json:"requestedAt,omitempty"`
}

type Change struct {
	Disabled *bool `json:"disabled"`
	Models   *bool `json:"models"`
}

func (s *Store) List(ctx context.Context, pending bool, you int64) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, login, email, role = 'administrator', state = 'disabled', models, created_at, last_sign_in, requested_at FROM account WHERE (state = 'pending') = ? ORDER BY requested_at, id`, pending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		var a Account
		if err = rows.Scan(&a.ID, &a.Login, &a.Email, &a.Admin, &a.Disabled, &a.Models, &a.CreatedAt, &a.LastSignIn, &a.RequestedAt); err != nil {
			return nil, err
		}
		a.You = a.ID == you
		out = append(out, a)
	}
	return out, rows.Err()
}

func MayUseModels(ctx context.Context, database *db.DB, id int64) error {
	var allowed bool
	err := database.QueryRowContext(ctx, `SELECT COALESCE((SELECT models AND state = 'active' FROM account WHERE id = ?), 1)`, id).Scan(&allowed)
	if err == nil && !allowed {
		err = apperr.Forbidden{Message: "The administrator has not allowed this account to use Sifty's models."}
	}
	return err
}

func missing(id int64) apperr.NotFound {
	return apperr.NotFound{Message: "No account has id " + strconv.FormatInt(id, 10) + "."}
}

func (s *Store) Approve(ctx context.Context, id int64, models bool) error {
	res, err := s.db.ExecContext(ctx, `UPDATE account SET state = 'active', models = ? WHERE id = ? AND state = 'pending'`, models, id)
	return changed(res, err, missing(id))
}

func (s *Store) Decline(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM account WHERE id = ? AND state = 'pending'`, id)
	return changed(res, err, missing(id))
}

func (s *Store) Update(ctx context.Context, actor, id int64, c Change) error {
	if c.Disabled != nil && *c.Disabled && id == actor {
		return apperr.Conflict{Message: ownText}
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account SET state = CASE WHEN ?1 IS NULL THEN state WHEN ?1 THEN 'disabled' ELSE 'active' END, models = COALESCE(?2, models) WHERE id = ?3 AND state != 'pending'`, c.Disabled, c.Models, id)
	if err = changed(res, err, missing(id)); err == nil && c.Disabled != nil && *c.Disabled {
		_, err = s.db.ExecContext(ctx, `DELETE FROM session WHERE account_id = ?`, id)
	}
	return err
}

func (s *Store) ResetPassword(ctx context.Context, id int64) (string, error) {
	password := make([]byte, 16)
	rand.Read(password)
	for i, b := range password {
		password[i] = alphabet[b%32]
	}
	hash, err := newHash(string(password))
	if err != nil {
		return "", err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account SET password = ?, temporary = 1 WHERE id = ? AND state != 'pending'`, hash, id)
	return string(password), changed(res, err, missing(id))
}

func deleteAccount(ctx context.Context, tx *sql.Tx, id int64) error {
	for _, q := range []string{
		`DELETE FROM application WHERE profile IN (SELECT id FROM profile WHERE account = ?1)`,
		`DELETE FROM job WHERE subject LIKE ?1 || ':%' OR kind = 'classify_facts' AND subject = CAST(?1 AS TEXT)
			OR kind = 'shortlist_check' AND CAST(substr(subject, 1, instr(subject, '/') - 1) AS INTEGER) IN (SELECT id FROM profile WHERE account = ?1)
			OR kind = 'analyze_document' AND CAST(subject AS INTEGER) IN (SELECT id FROM document WHERE account = ?1)`,
		`DELETE FROM account WHERE id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) Delete(ctx context.Context, actor, id int64, remove func(id int64) error) error {
	if id == actor {
		return apperr.Conflict{Message: ownText}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM account WHERE id = ? AND state != 'pending')`, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return missing(id)
	}
	if err := remove(id); err != nil {
		return err
	}
	if err := deleteAccount(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func PurgeUnused(ctx context.Context, database *db.DB, now time.Time, remove func(id int64) error) ([]int64, error) {
	cutoff := stamp(now.AddDate(-1, 0, 0))
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.QueryContext(ctx, `SELECT id FROM account WHERE role = 'member' AND max(created_at, last_sign_in, last_seen) <= ?`, cutoff)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, id := range ids {
		if err := remove(id); err != nil {
			return nil, fmt.Errorf("auth: remove files for account %d: %w", id, err)
		}
		if err := deleteAccount(ctx, tx, id); err != nil {
			return nil, fmt.Errorf("auth: delete account %d: %w", id, err)
		}
	}
	return ids, tx.Commit()
}
