package main

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/mail"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
)

const sessionCookie = "sifty_session"

const cookieLife = 400 * 24 * time.Hour

type signInReq struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type signedIn struct {
	Login              string   `json:"login"`
	Admin              bool     `json:"admin,omitempty"`
	MustChangePassword bool     `json:"mustChangePassword,omitempty"`
	HasPassword        bool     `json:"hasPassword"`
	Identities         []string `json:"identities"`
}

type passwordReq struct {
	Current string `json:"current"`
	New     string `json:"new"`
}

type challengeResp struct {
	Challenge string `json:"challenge"`
	Bits      int    `json:"bits"`
}

func clientAddress(r *http.Request, site string) string {
	address, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		address = r.RemoteAddr
	}
	if forwarded := r.Header.Get("X-Real-IP"); onSite(r, site) && address == "127.0.0.1" && net.ParseIP(forwarded) != nil {
		address = forwarded
	}
	return address
}

func sessionCookieFor(r *http.Request, site, token string, life time.Duration) *http.Cookie {
	return &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: onSite(r, site), SameSite: http.SameSiteStrictMode, MaxAge: int(life.Seconds())}
}

func onSite(r *http.Request, site string) bool {
	return site != "" && strings.EqualFold(r.Host, site)
}

func hasSession(accounts *auth.Store) func(*http.Request) (server.Who, error) {
	return func(r *http.Request) (server.Who, error) {
		if tokenOf(r) == "" {
			return server.Who{}, nil
		}
		who, _, err := accounts.Session(r.Context(), tokenOf(r))
		var refused apperr.Unauthorized
		if errors.As(err, &refused) {
			return server.Who{}, nil
		}
		return who, err
	}
}

func tokenOf(r *http.Request) string {
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value
	}
	return ""
}

func registerSession(mux *http.ServeMux, logger *slog.Logger, accounts *auth.Store, site string, sender mail.Sender, flags *features.Flags) {
	server.Handle(mux, "POST /api/session", logger, func(r *http.Request, req signInReq) (signedIn, error) {
		token, login, err := accounts.SignIn(r.Context(), req.Login, req.Password, clientAddress(r, site))
		if err != nil {
			return signedIn{}, err
		}
		server.SetCookie(r, sessionCookieFor(r, site, token, cookieLife))
		return signedIn{Login: login, HasPassword: true}, nil
	})
	server.Handle(mux, "GET /api/session", logger, func(r *http.Request, _ struct{}) (signedIn, error) {
		who, login, err := accounts.Session(r.Context(), tokenOf(r))
		if err != nil {
			return signedIn{}, err
		}
		identities, hasPassword, err := accounts.Identities(r.Context(), who.Account)
		return signedIn{Login: login, Admin: who.Admin, MustChangePassword: who.Temporary, HasPassword: hasPassword, Identities: identities}, err
	})
	server.Handle(mux, "DELETE /api/session/identities/{provider}", logger, func(r *http.Request, _ struct{}) (struct{}, error) {
		return struct{}{}, accounts.Disconnect(r.Context(), server.Account(r.Context()), r.PathValue("provider"))
	})
	server.Handle(mux, "PUT /api/session/password", logger, func(r *http.Request, req passwordReq) (struct{}, error) {
		token, err := accounts.ChangePassword(r.Context(), server.Account(r.Context()), req.Current, req.New, clientAddress(r, site))
		if err == nil {
			server.SetCookie(r, sessionCookieFor(r, site, token, cookieLife))
		}
		return struct{}{}, err
	})
	server.Handle(mux, "GET /api/access/challenge", logger, func(*http.Request, struct{}) (challengeResp, error) {
		return challengeResp{Challenge: accounts.Challenge(), Bits: auth.ChallengeBits}, nil
	})
	server.Handle(mux, "POST /api/access-requests", logger, func(r *http.Request, req auth.SignUpRequest) (struct{}, error) {
		if err := signUpOpen(r.Context(), flags); err != nil {
			return struct{}{}, err
		}
		if sender == nil {
			return struct{}{}, apperr.ServiceUnavailable{Message: "Sign-up by e-mail is not set up on this server."}
		}
		return struct{}{}, accounts.SignUp(r.Context(), req, clientAddress(r, site), sender, site)
	})
	server.Handle(mux, "POST /api/access-requests/confirm", logger, func(r *http.Request, req auth.ConfirmRequest) (signedIn, error) {
		if err := signUpOpen(r.Context(), flags); err != nil {
			return signedIn{}, err
		}
		sessionToken, login, err := accounts.Confirm(r.Context(), req.Token, req.Password)
		if err != nil {
			return signedIn{}, err
		}
		server.SetCookie(r, sessionCookieFor(r, site, sessionToken, cookieLife))
		return signedIn{Login: login, HasPassword: true, Identities: []string{}}, nil
	})
	server.Handle(mux, "POST /api/waitlist", logger, func(r *http.Request, req auth.JoinRequest) (struct{}, error) {
		return struct{}{}, accounts.Join(r.Context(), req, clientAddress(r, site))
	})
	server.Handle(mux, "DELETE /api/session", logger, func(r *http.Request, _ struct{}) (struct{}, error) {
		server.SetCookie(r, sessionCookieFor(r, site, "", -time.Second))
		return struct{}{}, accounts.SignOut(r.Context(), tokenOf(r))
	})
}

func signUpOpen(ctx context.Context, flags *features.Flags) error {
	open, err := flags.Enabled(ctx, features.SignUp, 0)
	if err == nil && !open {
		err = apperr.ServiceUnavailable{Message: "Sign-up is closed"}
	}
	return err
}

var providerAddresses = []auth.Provider{
	{Name: "google", Auth: "https://accounts.google.com/o/oauth2/v2/auth", Token: "https://oauth2.googleapis.com/token", User: "https://openidconnect.googleapis.com/v1/userinfo", Scopes: []string{"openid", "email"}, PKCE: true},
	{Name: "github", Auth: "https://github.com/login/oauth/authorize", Token: "https://github.com/login/oauth/access_token", User: "https://api.github.com/user", Emails: "https://api.github.com/user/emails", Scopes: []string{"user:email"}},
}

func clientVar(provider, part string) string {
	return strings.ToUpper(provider) + "_CLIENT_" + part
}

func offered(site string, secrets *models.Secrets) []auth.Provider {
	var out []auth.Provider
	for _, p := range providerAddresses {
		id, secret := clientVar(p.Name, "ID"), clientVar(p.Name, "SECRET")
		p.ID = cmp.Or(os.Getenv(id), secrets.Get(id))
		p.Secret = cmp.Or(os.Getenv(secret), secrets.Get(secret))
		if site != "" && p.ID != "" && p.Secret != "" {
			out = append(out, p)
		}
	}
	return out
}

func oauthCookie(value string, life int) *http.Cookie {
	return &http.Cookie{Name: "sifty_oauth", Value: value, Path: "/api/oauth/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: life}
}

func registerOAuth(mux *http.ServeMux, logger *slog.Logger, accounts *auth.Store, site string) {
	server.HandleRaw(mux, "GET /api/oauth/{provider}/start", nil, func(w http.ResponseWriter, r *http.Request) {
		var who server.Who
		var err error
		if r.URL.Query().Get("link") == "1" {
			if who, err = hasSession(accounts)(r); err == nil && (who.Account == 0 || who.Temporary) {
				err = apperr.Unauthorized{Message: "Sign in to Sifty."}
			}
		}
		var target, nonce string
		if err == nil {
			target, nonce, err = accounts.Begin(r.PathValue("provider"), who.Account)
		}
		if server.MapError(w, err, logger) {
			return
		}
		http.SetCookie(w, oauthCookie(nonce, 600))
		http.Redirect(w, r, target, http.StatusFound)
	})
	server.HandleRaw(mux, "GET /api/oauth/{provider}/callback", nil, func(w http.ResponseWriter, r *http.Request) {
		var nonce string
		if c, err := r.Cookie("sifty_oauth"); err == nil {
			nonce = c.Value
		}
		http.SetCookie(w, oauthCookie("", -1))
		q := r.URL.Query()
		token, to, err := accounts.Finish(r.Context(), r.PathValue("provider"), q.Get("state"), nonce, q.Get("code"), q.Get("error") != "", clientAddress(r, site))
		if err != nil {
			logger.Warn("provider sign-in failed", "provider", r.PathValue("provider"), "err", err)
		}
		if token != "" {
			http.SetCookie(w, sessionCookieFor(r, site, token, cookieLife))
		}
		http.Redirect(w, r, to, http.StatusFound)
	})
}

type accountList struct {
	Accounts []auth.Account `json:"accounts"`
}

type waitlistResp struct {
	Waitlist []auth.WaitlistEntry `json:"waitlist"`
}

func onAccount[Req, Resp any](do func(context.Context, int64, Req) (Resp, error)) func(*http.Request, Req) (Resp, error) {
	return func(r *http.Request, req Req) (Resp, error) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return do(r.Context(), id, req)
	}
}

func registerAdmin(mux *http.ServeMux, logger *slog.Logger, accounts *auth.Store, filesDir string) {
	server.HandleAdmin(mux, "GET /api/admin/waitlist", logger, func(r *http.Request, _ struct{}) (waitlistResp, error) {
		list, err := accounts.Waitlist(r.Context())
		return waitlistResp{list}, err
	})
	server.HandleAdmin(mux, "DELETE /api/admin/waitlist/{id}", logger, onAccount(func(ctx context.Context, id int64, _ struct{}) (struct{}, error) {
		return struct{}{}, accounts.DeleteWaitlist(ctx, id)
	}))
	server.HandleAdmin(mux, "GET /api/admin/accounts", logger, func(r *http.Request, _ struct{}) (accountList, error) {
		list, err := accounts.List(r.Context(), server.Account(r.Context()))
		return accountList{list}, err
	})
	server.HandleAdmin(mux, "PATCH /api/admin/accounts/{id}", logger, onAccount(func(ctx context.Context, id int64, change auth.Change) (struct{}, error) {
		return struct{}{}, accounts.Update(ctx, server.Account(ctx), id, change)
	}))
	server.HandleAdmin(mux, "POST /api/admin/accounts/{id}/reset-password", logger, onAccount(func(ctx context.Context, id int64, _ struct{}) (map[string]string, error) {
		password, err := accounts.ResetPassword(ctx, id)
		return map[string]string{"password": password}, err
	}))
	server.HandleAdmin(mux, "DELETE /api/admin/accounts/{id}", logger, onAccount(func(ctx context.Context, id int64, _ struct{}) (struct{}, error) {
		return struct{}{}, accounts.Delete(ctx, server.Account(ctx), id, func(id int64) error {
			return candidate.RemoveAccountFiles(filesDir, id)
		})
	}))
}
