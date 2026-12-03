package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"

	"github.com/sifty-works/sifty-server/internal/apperr"
)

const (
	noPassword = "!"
	stateLife  = 10 * time.Minute
)

var Messages = map[string]string{
	"wrong":      wrongText,
	"limit":      limitText,
	"exists":     takenText,
	"taken":      "This Google or GitHub account is linked to another Sifty account.",
	"email":      "Your Google or GitHub account has no verified e-mail.",
	"closed":     "Sign-up is closed.",
	"waitlisted": "Sign-up is closed, so we added the e-mail of this account to the waitlist.",
	"state":      "Start again.",
	"cancelled":  "Sign-in was cancelled.",
}

type Provider struct {
	Name, ID, Secret, Auth, Token, User, Emails string
	Scopes                                      []string
	PKCE                                        bool
}

func (s *Store) AdmitNewAccounts(open func(context.Context) (bool, error)) { s.open = open }

func (s *Store) Offer(site string, providers []Provider) { s.site, s.providers = site, providers }

func (s *Store) Providers() []string {
	out := []string{}
	for _, p := range s.providers {
		out = append(out, p.Name)
	}
	return out
}

func (s *Store) lookup(name string) (p Provider, cfg *oauth2.Config, ok bool) {
	i := slices.IndexFunc(s.providers, func(p Provider) bool { return p.Name == name })
	if i < 0 {
		return
	}
	p = s.providers[i]
	return p, &oauth2.Config{ClientID: p.ID, ClientSecret: p.Secret, Scopes: p.Scopes, RedirectURL: "https://" + s.site + "/api/oauth/" + name + "/callback",
		Endpoint: oauth2.Endpoint{AuthURL: p.Auth, TokenURL: p.Token, AuthStyle: oauth2.AuthStyleInParams}}, true
}

func (s *Store) Begin(provider string, account int64) (target, nonce string, err error) {
	p, cfg, ok := s.lookup(provider)
	if !ok {
		return "", "", apperr.NotFound{Message: "This sign-in is not available."}
	}
	raw := make([]byte, 16)
	rand.Read(raw)
	nonce = hex.EncodeToString(raw)
	payload := fmt.Sprintf("%d.%d.%s", account, s.now().Unix(), nonce)
	var options []oauth2.AuthCodeOption
	if p.PKCE {
		options = append(options, oauth2.S256ChallengeOption(s.sign("pkce:", nonce)))
	}
	return cfg.AuthCodeURL(payload+"."+s.sign("state:", provider+"."+payload), options...), nonce, nil
}

func (s *Store) verify(provider, state, nonce string) (account int64, ok bool) {
	i := strings.LastIndex(state, ".")
	if i < 0 || !hmac.Equal([]byte(state[i+1:]), []byte(s.sign("state:", provider+"."+state[:i]))) {
		return 0, false
	}
	var at int64
	var n string
	fmt.Sscanf(state[:i], "%d.%d.%s", &account, &at, &n)
	return account, hmac.Equal([]byte(n), []byte(nonce)) && s.now().Sub(time.Unix(at, 0)) <= stateLife
}

func (s *Store) identify(ctx context.Context, provider, code, nonce string) (subject, email string, err error) {
	p, cfg, _ := s.lookup(provider)
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Timeout: 10 * time.Second})
	var options []oauth2.AuthCodeOption
	if p.PKCE {
		options = append(options, oauth2.VerifierOption(s.sign("pkce:", nonce)))
	}
	tok, err := cfg.Exchange(ctx, code, options...)
	if err != nil {
		return "", "", err
	}
	client := cfg.Client(ctx, tok)
	get := func(url string, out any) error {
		resp, err := client.Get(url)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("%s answered %d", p.Name, resp.StatusCode)
		}
		return json.NewDecoder(resp.Body).Decode(out)
	}
	var u struct {
		Sub, Email    string
		EmailVerified bool `json:"email_verified"`
		ID            int64
	}
	if err = get(p.User, &u); err != nil {
		return "", "", err
	}
	subject = u.Sub
	if u.EmailVerified {
		email = u.Email
	}
	if p.Emails != "" {
		var list []struct {
			Email             string
			Primary, Verified bool
		}
		if err = get(p.Emails, &list); err != nil {
			return "", "", err
		}
		subject = strconv.FormatInt(u.ID, 10)
		for _, e := range list {
			if e.Primary && e.Verified {
				email = e.Email
			}
		}
	}
	if subject == "" || subject == "0" {
		err = errors.New("no subject")
	}
	return subject, email, err
}

func (s *Store) Finish(ctx context.Context, provider, state, nonce, code string, denied bool, address string) (token, to string, err error) {
	account, ok := s.verify(provider, state, nonce)
	to = "/?signin="
	if account != 0 {
		to = "/?link="
	}
	defer func() {
		if err != nil {
			token, to = "", to+"state"
		}
	}()
	switch {
	case !ok:
		return "", to + "state", nil
	case denied:
		return "", to + "cancelled", nil
	}
	subject, email, err := s.identify(ctx, provider, code, nonce)
	if err != nil {
		return
	}
	var owner int64
	var status string
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE(max(a.id), 0), COALESCE(max(a.state), '') FROM account_identity i JOIN account a ON a.id = i.account WHERE i.provider = ? AND i.subject = ?`, provider, subject).Scan(&owner, &status)
	if err != nil {
		return
	}
	found := owner != 0
	link := func(exec func(context.Context, string, ...any) (sql.Result, error), id int64) error {
		_, err := exec(ctx, `INSERT INTO account_identity (account, provider, subject, email, linked_at) VALUES (?, ?, ?, ?, ?)`, id, provider, subject, email, stamp(s.now()))
		return err
	}
	switch {
	case found && account != 0 && owner != account:
		return "", to + "taken", nil
	case found && account != 0:
		return "", to + provider, nil
	case account != 0:
		err = link(s.db.ExecContext, account)
		return "", to + provider, err
	case found && status == "active":
		token, err = openSession(ctx, s.db, owner, s.now())
		return token, "/", err
	case found:
		return "", to + "wrong", nil
	case email == "":
		return "", to + "email", nil
	}
	if s.open != nil {
		var open bool
		if open, err = s.open(ctx); err != nil {
			return "", "", err
		}
		if !open {
			return s.waitlistFromProvider(ctx, email, address, to)
		}
	}
	login := strings.ToLower(email)
	var taken bool
	taken, err = emailTaken(ctx, s.db, email)
	if err != nil {
		return "", "", err
	}
	if taken {
		return "", to + "exists", nil
	}
	var sessionToken string
	err = s.enrol(ctx, login, noPassword, email, address, func(tx *sql.Tx, id int64) error {
		if err := link(tx.ExecContext, id); err != nil {
			return err
		}
		var e error
		sessionToken, e = openSession(ctx, tx, id, s.now())
		return e
	})
	switch err.(type) {
	case apperr.TooManyRequests, apperr.ServiceUnavailable:
		return "", to + "limit", nil
	}
	if err != nil {
		return "", "", err
	}
	return sessionToken, "/", nil
}

func (s *Store) Identities(ctx context.Context, id int64) (list []string, hasPassword bool, err error) {
	var joined string
	err = s.db.QueryRowContext(ctx, `SELECT a.password != ?, COALESCE(group_concat(i.provider), '') FROM account a LEFT JOIN account_identity i ON i.account = a.id WHERE a.id = ?`, noPassword, id).Scan(&hasPassword, &joined)
	list = []string{}
	if joined != "" {
		list = strings.Split(joined, ",")
		slices.Sort(list)
	}
	return list, hasPassword, err
}

func (s *Store) Disconnect(ctx context.Context, id int64, provider string) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM account_identity WHERE account = ?1 AND provider = ?2 AND ((SELECT password FROM account WHERE id = ?1) != ?3 OR EXISTS (SELECT 1 FROM account_identity WHERE account = ?1 AND provider != ?2))`, id, provider, noPassword)
	return changed(res, err, apperr.Conflict{Message: "This is the only way to sign in, or it is not connected."})
}

func (s *Store) waitlistFromProvider(ctx context.Context, email, address, to string) (string, string, error) {
	taken, err := emailTaken(ctx, s.db, email)
	if err != nil || taken {
		return "", to + "exists", err
	}
	own, network := networkOf(address)
	res, err := s.db.ExecContext(ctx, `INSERT INTO waitlist (email, joined_at, address, network) SELECT ?, ?, ?, ? WHERE (SELECT count(*) FROM waitlist) < ? ON CONFLICT (email) DO NOTHING`, email, stamp(s.now()), own, network, waitlistCap)
	if err != nil {
		return "", "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		var listed bool
		if err := s.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM waitlist WHERE email = ?)`, email).Scan(&listed); err != nil || !listed {
			return "", to + "closed", err
		}
	}
	return "", to + "waitlisted", nil
}
