package auth

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/server"
)

const (
	iterations    = 600000
	minPassword   = 12
	sessionLife   = 30 * 24 * time.Hour
	maxWait       = 5 * time.Minute
	wrongText     = "Wrong login or password"
	noAccountText = "No account yet. Make one on the machine that holds the data: sifty account add <login>"
	unknownHash   = "pbkdf2-sha256$600000$c2lmdHktdW5rbm93bg$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
)

var enc = base64.RawStdEncoding

type streak struct {
	count int
	last  time.Time
}

type Store struct {
	db     *db.DB
	now    func() time.Time
	mu     sync.Mutex
	failed map[string]*streak
	key    []byte
	used   map[string]time.Time

	site      string
	providers []Provider
	open      func(context.Context) (bool, error)
}

func New(database *db.DB, now func() time.Time) *Store {
	key := make([]byte, 32)
	rand.Read(key)
	return &Store{db: database, now: now, failed: map[string]*streak{}, key: key, used: map[string]time.Time{}}
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func newHash(password string) (string, error) {
	if utf8.RuneCountInString(password) < minPassword {
		return "", apperr.Invalid{Message: "The password needs at least " + strconv.Itoa(minPassword) + " characters."}
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	key, err := pbkdf2.Key(sha256.New, password, salt, iterations, 32)
	return strings.Join([]string{"pbkdf2-sha256", strconv.Itoa(iterations), enc.EncodeToString(salt), enc.EncodeToString(key)}, "$"), err
}

func checkPassword(stored, password string) bool {
	parts := strings.Split(stored, "$")
	if len(parts) != 4 {
		return false
	}
	n, _ := strconv.Atoi(parts[1])
	salt, _ := enc.DecodeString(parts[2])
	want, _ := enc.DecodeString(parts[3])
	got, err := pbkdf2.Key(sha256.New, password, salt, n, len(want))
	return err == nil && len(want) > 0 && subtle.ConstantTimeCompare(got, want) == 1
}

func changed(res sql.Result, err error, none error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return none
	}
	return nil
}

func (s *Store) Add(ctx context.Context, login, password string) (int64, error) {
	hash, err := newHash(password)
	if err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO account (login, password, created_at, role, state) VALUES (?, ?, ?, 'administrator', 'active') ON CONFLICT(login) DO NOTHING`, login, hash, stamp(s.now()))
	if err = changed(res, err, apperr.Conflict{Message: "An account with this login already exists."}); err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) SetPassword(ctx context.Context, login, password string) error {
	hash, err := newHash(password)
	if err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE account SET password = ?, temporary = 0 WHERE login = ?`, hash, login)
	return changed(res, err, apperr.NotFound{Message: "No account has this login."})
}

func (s *Store) refusal(ctx context.Context, text string) error {
	var exists bool
	if err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM account)`).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return apperr.Unauthorized{Message: noAccountText, NoAccount: true}
	}
	return apperr.Unauthorized{Message: text}
}

func (s *Store) SignIn(ctx context.Context, login, password, address string) (string, string, error) {
	lower := strings.ToLower(login)
	noAccountKeys := []string{"login:" + lower, "address:" + address}
	now := s.now()
	if wait := s.wait(noAccountKeys, now); wait > 0 {
		return "", "", tooMany(wait)
	}
	var id int64
	var stored, state, actualLogin string
	err := s.db.QueryRowContext(ctx, `SELECT id, password, state, login FROM account WHERE login = ? COLLATE NOCASE`, login).Scan(&id, &stored, &state, &actualLogin)
	if errors.Is(err, sql.ErrNoRows) {
		err = s.db.QueryRowContext(ctx, `SELECT id, password, state, login FROM account WHERE email = ? COLLATE NOCASE AND password != ? AND (SELECT count(*) FROM account WHERE email = ? COLLATE NOCASE AND password != ?) = 1`, login, noPassword, login, noPassword).Scan(&id, &stored, &state, &actualLogin)
	}
	if errors.Is(err, sql.ErrNoRows) {
		stored, id = unknownHash, 0
	} else if err != nil {
		return "", "", err
	}
	if stored == noPassword {
		stored, id = unknownHash, 0
	}
	keys := noAccountKeys
	if id != 0 {
		keys = []string{"account:" + strconv.FormatInt(id, 10), "address:" + address}
		if wait := s.wait(keys, now); wait > 0 {
			return "", "", tooMany(wait)
		}
	}
	if checkPassword(stored, password) && id != 0 && state == "active" {
		s.mu.Lock()
		for _, k := range keys {
			delete(s.failed, k)
		}
		s.mu.Unlock()
		token, err := openSession(ctx, s.db, id, now)
		return token, actualLogin, err
	}
	s.fail(keys, now)
	return "", "", s.refusal(ctx, wrongText)
}

func openSession(ctx context.Context, ex interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, id int64, now time.Time) (string, error) {
	raw := make([]byte, 32)
	rand.Read(raw)
	token := base64.RawURLEncoding.EncodeToString(raw)
	_, err := ex.ExecContext(ctx, `INSERT INTO session (token_hash, account_id, created_at, last_used_at) VALUES (?, ?, ?, ?)`, tokenHash(token), id, stamp(now), stamp(now))
	return token, err
}

func (s *Store) Session(ctx context.Context, token string) (who server.Who, login string, err error) {
	now := s.now()
	err = s.db.QueryRowContext(ctx, `SELECT a.id, a.login, a.role = 'administrator', a.temporary FROM session s JOIN account a ON a.id = s.account_id WHERE s.token_hash = ? AND s.last_used_at > ? AND a.state = 'active'`, tokenHash(token), stamp(now.Add(-sessionLife))).Scan(&who.Account, &login, &who.Admin, &who.Temporary)
	if errors.Is(err, sql.ErrNoRows) {
		return server.Who{}, "", s.refusal(ctx, "Sign in to Sifty.")
	}
	if err != nil {
		return server.Who{}, "", err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE session SET last_used_at = ? WHERE token_hash = ? AND last_used_at < ?`, stamp(now), tokenHash(token), stamp(now.Add(-time.Hour)))
	return who, login, err
}

func (s *Store) ChangePassword(ctx context.Context, id int64, current, next, address string) (string, error) {
	var login, stored string
	if err := s.db.QueryRowContext(ctx, `SELECT login, password FROM account WHERE id = ?`, id).Scan(&login, &stored); err != nil {
		return "", err
	}
	now, keys := s.now(), []string{"account:" + strconv.FormatInt(id, 10), "address:" + address}
	if wait := s.wait(keys, now); wait > 0 {
		return "", tooMany(wait)
	}
	if !checkPassword(stored, current) {
		s.fail(keys, now)
		return "", apperr.Invalid{Message: "The current password is wrong."}
	}
	if err := s.SetPassword(ctx, login, next); err != nil {
		return "", err
	}
	return openSession(ctx, s.db, id, now)
}

func (s *Store) SignOut(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM session WHERE token_hash = ?`, tokenHash(token))
	return err
}

func Purge(ctx context.Context, database *db.DB, now time.Time) error {
	if _, err := database.ExecContext(ctx, `DELETE FROM session WHERE last_used_at <= ?`, stamp(now.Add(-sessionLife))); err != nil {
		return err
	}
	if _, err := database.ExecContext(ctx, `UPDATE waitlist SET address = '', network = '' WHERE joined_at <= ? AND address != ''`, stamp(now.Add(-24*time.Hour))); err != nil {
		return err
	}
	if _, err := database.ExecContext(ctx, `UPDATE account SET address = '', network = '' WHERE created_at <= ? AND address != ''`, stamp(now.Add(-24*time.Hour))); err != nil {
		return err
	}
	_, err := database.ExecContext(ctx, `DELETE FROM waitlist WHERE joined_at <= ?`, stamp(now.AddDate(-1, 0, 0)))
	return err
}

func waitFor(count int) time.Duration {
	if count < 5 {
		return 0
	}
	return min(time.Second<<min(count-5, 9), maxWait)
}

func (s *Store) wait(keys []string, now time.Time) (longest time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for key, e := range s.failed {
		if now.After(e.last.Add(waitFor(e.count) + maxWait)) {
			delete(s.failed, key)
		}
	}
	for _, k := range keys {
		if e := s.failed[k]; e != nil {
			longest = max(longest, e.last.Add(waitFor(e.count)).Sub(now))
		}
	}
	return longest
}

func (s *Store) fail(keys []string, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		if s.failed[k] == nil {
			s.failed[k] = &streak{}
		}
		s.failed[k].count++
		s.failed[k].last = now
	}
}

func tooMany(wait time.Duration) error {
	secs := int(math.Ceil(wait.Seconds()))
	n, unit := secs, "second"
	if secs >= 60 {
		n, unit = (secs+59)/60, "minute"
	}
	if n != 1 {
		unit += "s"
	}
	return apperr.TooManyRequests{Message: fmt.Sprintf("Too many attempts. Try again in %d %s.", n, unit), RetryAfter: secs}
}
