package auth

import (
	"context"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
)

type JoinRequest struct {
	Email     string `json:"email"`
	Website   string `json:"website"`
	Challenge string `json:"challenge"`
	Nonce     string `json:"nonce"`
}

type WaitlistEntry struct {
	ID       int64  `json:"id"`
	Email    string `json:"email"`
	JoinedAt string `json:"joinedAt"`
}

func (s *Store) Join(ctx context.Context, in JoinRequest, address string) error {
	email, issued, err := s.check(in.Email, in.Website, in.Challenge, in.Nonce)
	if err != nil || email == "" {
		return err
	}
	now := s.now()
	own, network := networkOf(address)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	since := stamp(now.Add(-24 * time.Hour))
	var fromAddress, fromNetwork, listed int
	err = tx.QueryRowContext(ctx, `SELECT total(address = ? AND joined_at > ?), total(network = ? AND joined_at > ?), count(*) FROM waitlist`,
		own, since, network, since).Scan(&fromAddress, &fromNetwork, &listed)
	switch {
	case err != nil:
		return err
	case limited(fromAddress, fromNetwork):
		return overLimit
	case listed >= waitlistCap:
		return apperr.Busy{Message: fullText}
	case !s.spend(in.Challenge, issued, now, true):
		return apperr.Invalid{Message: refreshText}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO waitlist (email, joined_at, address, network) VALUES (?, ?, ?, ?) ON CONFLICT (email) DO NOTHING`, email, stamp(now), own, network); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) Waitlist(ctx context.Context) ([]WaitlistEntry, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, email, joined_at FROM waitlist ORDER BY joined_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WaitlistEntry{}
	for rows.Next() {
		var e WaitlistEntry
		if err = rows.Scan(&e.ID, &e.Email, &e.JoinedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

func (s *Store) DeleteWaitlist(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM waitlist WHERE id = ?`, id)
	return changed(res, err, apperr.NotFound{Message: "That address is not on the waitlist."})
}
