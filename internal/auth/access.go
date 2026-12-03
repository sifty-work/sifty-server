package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"math/big"
	"net/mail"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	imail "github.com/sifty-works/sifty-server/internal/mail"
)

const (
	challengeMin   = 3 * time.Second
	challengeMax   = 10 * time.Minute
	refreshText    = "Refresh the page and try again."
	limitText      = "Too many requests from your network. Try again tomorrow."
	fullText       = "The list is full for now."
	waitlistCap    = 1000
	takenText      = "An account with this e-mail exists. Sign in instead."
	emailCapText   = "We already sent a link to this address. Check your mail, or try again tomorrow."
	capText        = "Sign-up is closed for now. Try again later."
	mailFailText   = "We could not send the mail. Try again later."
	expiredText    = "This link has expired or was already used. Sign up again."
	signupCap      = 50
	emailSignupCap = 3
	confirmSubject = "Confirm your e-mail for Sifty"
)

var ChallengeBits = 18

type SignUpRequest struct {
	Email     string `json:"email"`
	Website   string `json:"website"`
	Challenge string `json:"challenge"`
	Nonce     string `json:"nonce"`
}

type ConfirmRequest struct {
	Token    string `json:"token"`
	Password string `json:"password"`
}

func (s *Store) sign(prefix, payload string) string {
	m := hmac.New(sha256.New, s.key)
	m.Write([]byte(prefix + payload))
	return hex.EncodeToString(m.Sum(nil))
}

func (s *Store) Challenge() string {
	payload := strconv.FormatInt(s.now().UnixNano(), 10)
	return payload + "." + s.sign("challenge:", payload)
}

func (s *Store) issued(challenge string) (time.Time, bool) {
	payload, signature, ok := strings.Cut(challenge, ".")
	if !ok || !hmac.Equal([]byte(signature), []byte(s.sign("challenge:", payload))) {
		return time.Time{}, false
	}
	n, err := strconv.ParseInt(payload, 10, 64)
	return time.Unix(0, n), err == nil
}

func solved(challenge, nonce string, bits int) bool {
	sum := sha256.Sum256([]byte(challenge + ":" + nonce))
	return new(big.Int).SetBytes(sum[:]).BitLen() <= 256-bits
}

func (s *Store) spend(challenge string, issued, now time.Time, mark bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, taken := s.used[challenge]; taken || !mark {
		return !taken
	}
	for c, at := range s.used {
		if now.Sub(at) > challengeMax {
			delete(s.used, c)
		}
	}
	s.used[challenge] = issued
	return true
}

func networkOf(address string) (string, string) {
	ip, err := netip.ParseAddr(address)
	if err != nil {
		return address, address
	}
	if ip = ip.Unmap(); ip.Is4() {
		return ip.String(), netip.PrefixFrom(ip, 24).Masked().String()
	}
	prefix := netip.PrefixFrom(ip, 64).Masked().String()
	return prefix, prefix
}

func (s *Store) check(email, website, challenge, nonce string) (string, time.Time, error) {
	now := s.now()
	issued, genuine := s.issued(challenge)
	if website != "" || genuine && now.Sub(issued) < challengeMin {
		return "", issued, nil
	}
	if !genuine || now.Sub(issued) > challengeMax || !solved(challenge, nonce, ChallengeBits) || !s.spend(challenge, issued, now, false) {
		return "", issued, apperr.Invalid{Message: refreshText}
	}
	email = strings.TrimSpace(email)
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return "", issued, apperr.Invalid{Message: "Enter one e-mail address."}
	}
	return parsed.Address, issued, nil
}

func signupTokenHash(token string) []byte {
	sum := sha256.Sum256([]byte("signup:" + token))
	return sum[:]
}

func emailTaken(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, email string) (bool, error) {
	var taken bool
	err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM account WHERE email = ? COLLATE NOCASE OR login = ? COLLATE NOCASE)`, email, email).Scan(&taken)
	return taken, err
}

func signupCounts(ctx context.Context, q interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}, own, network, email, since string) (fromAddr, fromNet, fromEmail, total int, err error) {
	err = q.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM signup WHERE address = ?1 AND created_at > ?4)
		+ (SELECT count(*) FROM account WHERE address = ?1 AND created_at > ?4),
		(SELECT count(*) FROM signup WHERE network = ?2 AND created_at > ?4)
		+ (SELECT count(*) FROM account WHERE network = ?2 AND created_at > ?4),
		(SELECT count(*) FROM signup WHERE email = ?3 COLLATE NOCASE AND created_at > ?4),
		(SELECT count(*) FROM signup WHERE created_at > ?4)
		+ (SELECT count(*) FROM account WHERE created_at > ?4)`,
		own, network, email, since).Scan(&fromAddr, &fromNet, &fromEmail, &total)
	return
}

func (s *Store) SignUp(ctx context.Context, in SignUpRequest, address string, sender imail.Sender, site string) error {
	email, issued, err := s.check(in.Email, in.Website, in.Challenge, in.Nonce)
	if err != nil || email == "" {
		return err
	}
	if !s.spend(in.Challenge, issued, s.now(), true) {
		return apperr.Invalid{Message: refreshText}
	}

	now := s.now()
	own, network := networkOf(address)
	since := stamp(now.Add(-24 * time.Hour))

	raw := make([]byte, 32)
	rand.Read(raw)
	token := hex.EncodeToString(raw)
	thash := signupTokenHash(token)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	fromAddress, fromNetwork, fromEmail, total, err := signupCounts(ctx, tx, own, network, email, since)
	if err != nil {
		return err
	}

	taken, err := emailTaken(ctx, tx, email)
	if err != nil {
		return err
	}

	switch {
	case limited(fromAddress, fromNetwork):
		return overLimit
	case fromEmail >= emailSignupCap:
		return apperr.TooManyRequests{Message: emailCapText, RetryAfter: 24 * 3600}
	case total >= signupCap:
		return apperr.ServiceUnavailable{Message: capText}
	case taken:
		return apperr.Conflict{Message: takenText}
	}

	if _, err := tx.ExecContext(ctx, `INSERT INTO signup (email, token_hash, created_at, address, network) VALUES (?, ?, ?, ?, ?)`,
		strings.ToLower(email), thash, stamp(now), own, network); err != nil {
		return err
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	confirmURL := "https://" + site + "/?confirm=" + token
	body := "Open this link to finish creating your Sifty account: " + confirmURL + "\n\nThe link works once, within 24 hours. If you did not sign up, ignore this mail; no account is made.\n\nDo not reply to this mail."
	if err := sender.Send(ctx, email, confirmSubject, body); err != nil {
		s.db.ExecContext(ctx, `DELETE FROM signup WHERE token_hash = ?`, thash)
		return apperr.BadGateway{Message: mailFailText, Err: err}
	}

	return nil
}

func (s *Store) Confirm(ctx context.Context, token, password string) (string, string, error) {
	now := s.now()
	since := stamp(now.Add(-24 * time.Hour))
	thash := signupTokenHash(token)

	var email, address, network string
	err := s.db.QueryRowContext(ctx, `SELECT email, address, network FROM signup WHERE token_hash = ? AND created_at > ?`, thash, since).Scan(&email, &address, &network)
	if err == sql.ErrNoRows {
		return "", "", apperr.Gone{Message: expiredText}
	}
	if err != nil {
		return "", "", err
	}

	hash, err := newHash(password)
	if err != nil {
		return "", "", err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback()

	taken, err := emailTaken(ctx, tx, email)
	if err != nil {
		return "", "", err
	}
	if taken {
		return "", "", apperr.Conflict{Message: takenText}
	}

	res, err := tx.ExecContext(ctx, `INSERT INTO account (login, password, created_at, role, state, email, address, network, models) VALUES (?, ?, ?, 'member', 'active', ?, ?, ?, 0)`,
		email, hash, stamp(now), email, address, network)
	if err != nil {
		return "", "", err
	}
	accountID, err := res.LastInsertId()
	if err != nil {
		return "", "", err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM signup WHERE email = ? COLLATE NOCASE`, email); err != nil {
		return "", "", err
	}

	sessionToken, err := openSession(ctx, tx, accountID, now)
	if err != nil {
		return "", "", err
	}
	return sessionToken, email, tx.Commit()
}

func PurgeSignups(ctx context.Context, database interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, now time.Time) error {
	_, err := database.ExecContext(ctx, `DELETE FROM signup WHERE created_at <= ?`, stamp(now.Add(-24*time.Hour)))
	return err
}

var overLimit = apperr.TooManyRequests{Message: limitText, RetryAfter: 24 * 3600}

func limited(fromAddress, fromNetwork int) bool { return fromAddress >= 3 || fromNetwork >= 10 }

func (s *Store) enrol(ctx context.Context, login, hash, email, address string, after func(*sql.Tx, int64) error) error {
	now := s.now()
	own, network := networkOf(address)
	since := stamp(now.Add(-24 * time.Hour))
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	fromAddress, fromNetwork, _, total, err := signupCounts(ctx, tx, own, network, "", since)
	if err != nil {
		return err
	}
	switch {
	case limited(fromAddress, fromNetwork):
		return overLimit
	case total >= signupCap:
		return apperr.ServiceUnavailable{Message: capText}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO account (login, password, created_at, role, state, email, address, network, models) VALUES (?, ?, ?, 'member', 'active', ?, ?, ?, 0)`,
		login, hash, stamp(now), email, own, network)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return err
	}
	if err = after(tx, id); err != nil {
		return err
	}
	return tx.Commit()
}
