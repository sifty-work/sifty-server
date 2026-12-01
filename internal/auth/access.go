package auth

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"math/big"
	"net/mail"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
)

const (
	challengeMin = 3 * time.Second
	challengeMax = 10 * time.Minute
	refreshText  = "Refresh the page and try again."
	closedText   = "Requests are closed for now. Try again later."
	limitText    = "Too many requests from your network. Try again tomorrow."
)

var ChallengeBits = 18

var loginPattern = regexp.MustCompile(`^[A-Za-z0-9._-]{3,40}$`)

type AccessRequest struct {
	Login     string `json:"login"`
	Password  string `json:"password"`
	Email     string `json:"email"`
	Website   string `json:"website"`
	Challenge string `json:"challenge"`
	Nonce     string `json:"nonce"`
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

func (s *Store) Request(ctx context.Context, in AccessRequest, address string) error {
	now := s.now()
	issued, genuine := s.issued(in.Challenge)
	if in.Website != "" || genuine && now.Sub(issued) < challengeMin {
		return nil
	}
	if !genuine || now.Sub(issued) > challengeMax || !solved(in.Challenge, in.Nonce, ChallengeBits) || !s.spend(in.Challenge, issued, now, false) {
		return apperr.Invalid{Message: refreshText}
	}
	email := strings.TrimSpace(in.Email)
	parsed, err := mail.ParseAddress(email)
	switch {
	case !loginPattern.MatchString(in.Login):
		return apperr.Invalid{Message: "The login needs 3 to 40 letters, digits, dots, underscores or dashes."}
	case err != nil || parsed.Address != email || len(email) > 254:
		return apperr.Invalid{Message: "Enter one e-mail address."}
	}
	hash, err := newHash(in.Password)
	if err != nil {
		return err
	}
	return s.enrol(ctx, in.Login, hash, parsed.Address, address, false, func(*sql.Tx, int64) error {
		if !s.spend(in.Challenge, issued, now, true) {
			return apperr.Invalid{Message: refreshText}
		}
		return nil
	})
}

func (s *Store) enrol(ctx context.Context, login, hash, email, address string, unique bool, after func(*sql.Tx, int64) error) error {
	now := s.now()
	own, network := networkOf(address)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	since := stamp(now.Add(-24 * time.Hour))
	var waiting, fromAddress, fromNetwork int
	err = tx.QueryRowContext(ctx, `SELECT total(state = 'pending'), total(address = ? AND requested_at > ?), total(network = ? AND requested_at > ?) FROM account`,
		own, since, network, since).Scan(&waiting, &fromAddress, &fromNetwork)
	var taken bool
	base := login
	for n := 1; err == nil; n++ {
		err = tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM account WHERE login = ?)`, login).Scan(&taken)
		if !taken || !unique {
			break
		}
		login = base + strconv.Itoa(n)
	}
	switch {
	case err != nil:
		return err
	case waiting >= 20:
		return apperr.Busy{Message: closedText}
	case fromAddress >= 3 || fromNetwork >= 10:
		return apperr.TooManyRequests{Message: limitText, RetryAfter: 24 * 3600}
	case taken:
		return apperr.Conflict{Message: "This login is taken."}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO account (login, password, created_at, role, state, email, requested_at, address, network) VALUES (?, ?, ?, 'member', 'pending', ?, ?, ?, ?)`, login, hash, stamp(now), email, stamp(now), own, network)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil {
		err = after(tx, id)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
