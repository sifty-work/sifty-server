package auth

import "time"

const ActiveAccountIDs = `SELECT id FROM account WHERE state='active'`

const ActiveAccountCount = `SELECT count(*) FROM account WHERE state='active'`

func SignedInAccountIDs(now time.Time) (string, []any) {
	return `SELECT s.account_id FROM session s JOIN account a ON a.id = s.account_id WHERE a.state='active' AND s.last_used_at > ?`, []any{stamp(now.Add(-sessionLife))}
}
