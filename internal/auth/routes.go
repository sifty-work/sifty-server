package auth

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/mail"
	"github.com/sifty-works/sifty-server/internal/server"
)

const SessionCookie = "sifty_session"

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

type accountList struct {
	Accounts []Account `json:"accounts"`
}

type waitlistResp struct {
	Waitlist []WaitlistEntry `json:"waitlist"`
}

var ProviderAddresses = []Provider{
	{Name: "google", Auth: "https://accounts.google.com/o/oauth2/v2/auth", Token: "https://oauth2.googleapis.com/token", User: "https://openidconnect.googleapis.com/v1/userinfo", Scopes: []string{"openid", "email"}, PKCE: true},
	{Name: "github", Auth: "https://github.com/login/oauth/authorize", Token: "https://github.com/login/oauth/access_token", User: "https://api.github.com/user", Emails: "https://api.github.com/user/emails", Scopes: []string{"user:email"}},
}

func OfferedProviders(site string, credential func(provider, part string) string) []Provider {
	var out []Provider
	for _, p := range ProviderAddresses {
		p.ID, p.Secret = credential(p.Name, "ID"), credential(p.Name, "SECRET")
		if site != "" && p.ID != "" && p.Secret != "" {
			out = append(out, p)
		}
	}
	return out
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
	return &http.Cookie{Name: SessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: onSite(r, site), SameSite: http.SameSiteStrictMode, MaxAge: int(life.Seconds())}
}

func onSite(r *http.Request, site string) bool {
	return site != "" && strings.EqualFold(r.Host, site)
}

func HasSession(s *Store) func(*http.Request) (server.Who, error) {
	return func(r *http.Request) (server.Who, error) {
		if tokenOf(r) == "" {
			return server.Who{}, nil
		}
		who, _, err := s.Session(r.Context(), tokenOf(r))
		var refused apperr.Unauthorized
		if errors.As(err, &refused) {
			return server.Who{}, nil
		}
		return who, err
	}
}

func tokenOf(r *http.Request) string {
	if c, err := r.Cookie(SessionCookie); err == nil {
		return c.Value
	}
	return ""
}

func (s *Store) signUpOpen(ctx context.Context) error {
	if s.open == nil {
		return apperr.ServiceUnavailable{Message: "Sign-up is closed"}
	}
	open, err := s.open(ctx)
	if err == nil && !open {
		err = apperr.ServiceUnavailable{Message: "Sign-up is closed"}
	}
	return err
}

func RegisterSessionRoutes(mux *http.ServeMux, logger *slog.Logger, s *Store, site string, sender mail.Sender) {
	server.Handle(mux, "POST /api/session", logger, func(r *http.Request, req signInReq) (signedIn, error) {
		token, login, err := s.SignIn(r.Context(), req.Login, req.Password, clientAddress(r, site))
		if err != nil {
			return signedIn{}, err
		}
		server.SetCookie(r, sessionCookieFor(r, site, token, cookieLife))
		return signedIn{Login: login, HasPassword: true}, nil
	})
	server.Handle(mux, "GET /api/session", logger, func(r *http.Request, _ struct{}) (signedIn, error) {
		who, login, err := s.Session(r.Context(), tokenOf(r))
		if err != nil {
			return signedIn{}, err
		}
		identities, hasPassword, err := s.Identities(r.Context(), who.Account)
		return signedIn{Login: login, Admin: who.Admin, MustChangePassword: who.Temporary, HasPassword: hasPassword, Identities: identities}, err
	})
	server.Handle(mux, "DELETE /api/session/identities/{provider}", logger, func(r *http.Request, _ struct{}) (struct{}, error) {
		return struct{}{}, s.Disconnect(r.Context(), server.Account(r.Context()), r.PathValue("provider"))
	})
	server.Handle(mux, "PUT /api/session/password", logger, func(r *http.Request, req passwordReq) (struct{}, error) {
		token, err := s.ChangePassword(r.Context(), server.Account(r.Context()), req.Current, req.New, clientAddress(r, site))
		if err == nil {
			server.SetCookie(r, sessionCookieFor(r, site, token, cookieLife))
		}
		return struct{}{}, err
	})
	server.Handle(mux, "GET /api/access/challenge", logger, func(*http.Request, struct{}) (challengeResp, error) {
		return challengeResp{Challenge: s.Challenge(), Bits: ChallengeBits}, nil
	})
	server.Handle(mux, "POST /api/access-requests", logger, func(r *http.Request, req SignUpRequest) (struct{}, error) {
		if err := s.signUpOpen(r.Context()); err != nil {
			return struct{}{}, err
		}
		if sender == nil {
			return struct{}{}, apperr.ServiceUnavailable{Message: "Sign-up by e-mail is not set up on this server."}
		}
		return struct{}{}, s.SignUp(r.Context(), req, clientAddress(r, site), sender, site)
	})
	server.Handle(mux, "POST /api/access-requests/confirm", logger, func(r *http.Request, req ConfirmRequest) (signedIn, error) {
		if err := s.signUpOpen(r.Context()); err != nil {
			return signedIn{}, err
		}
		sessionToken, login, err := s.Confirm(r.Context(), req.Token, req.Password)
		if err != nil {
			return signedIn{}, err
		}
		server.SetCookie(r, sessionCookieFor(r, site, sessionToken, cookieLife))
		return signedIn{Login: login, HasPassword: true, Identities: []string{}}, nil
	})
	server.Handle(mux, "POST /api/waitlist", logger, func(r *http.Request, req JoinRequest) (struct{}, error) {
		return struct{}{}, s.Join(r.Context(), req, clientAddress(r, site))
	})
	server.Handle(mux, "DELETE /api/session", logger, func(r *http.Request, _ struct{}) (struct{}, error) {
		server.SetCookie(r, sessionCookieFor(r, site, "", -time.Second))
		return struct{}{}, s.SignOut(r.Context(), tokenOf(r))
	})
}

func oauthCookie(value string, life int) *http.Cookie {
	return &http.Cookie{Name: "sifty_oauth", Value: value, Path: "/api/oauth/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: life}
}

func RegisterOAuthRoutes(mux *http.ServeMux, logger *slog.Logger, s *Store, site string) {
	server.HandleRaw(mux, "GET /api/oauth/{provider}/start", nil, func(w http.ResponseWriter, r *http.Request) {
		var who server.Who
		var err error
		if r.URL.Query().Get("link") == "1" {
			if who, err = HasSession(s)(r); err == nil && (who.Account == 0 || who.Temporary) {
				err = apperr.Unauthorized{Message: "Sign in to Sifty."}
			}
		}
		var target, nonce string
		if err == nil {
			target, nonce, err = s.Begin(r.PathValue("provider"), who.Account)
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
		token, to, err := s.Finish(r.Context(), r.PathValue("provider"), q.Get("state"), nonce, q.Get("code"), q.Get("error") != "", clientAddress(r, site))
		if err != nil {
			logger.Warn("provider sign-in failed", "provider", r.PathValue("provider"), "err", err)
		}
		if token != "" {
			http.SetCookie(w, sessionCookieFor(r, site, token, cookieLife))
		}
		http.Redirect(w, r, to, http.StatusFound)
	})
}

func onAccount[Req, Resp any](do func(context.Context, int64, Req) (Resp, error)) func(*http.Request, Req) (Resp, error) {
	return func(r *http.Request, req Req) (Resp, error) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return do(r.Context(), id, req)
	}
}

func RegisterAdminRoutes(mux *http.ServeMux, logger *slog.Logger, s *Store, owners AccountOwners, removeFiles func(account int64) error) {
	server.HandleAdmin(mux, "GET /api/admin/waitlist", logger, func(r *http.Request, _ struct{}) (waitlistResp, error) {
		list, err := s.Waitlist(r.Context())
		return waitlistResp{list}, err
	})
	server.HandleAdmin(mux, "DELETE /api/admin/waitlist/{id}", logger, onAccount(func(ctx context.Context, id int64, _ struct{}) (struct{}, error) {
		return struct{}{}, s.DeleteWaitlist(ctx, id)
	}))
	server.HandleAdmin(mux, "GET /api/admin/accounts", logger, func(r *http.Request, _ struct{}) (accountList, error) {
		list, err := s.List(r.Context(), server.Account(r.Context()))
		return accountList{list}, err
	})
	server.HandleAdmin(mux, "PATCH /api/admin/accounts/{id}", logger, onAccount(func(ctx context.Context, id int64, change Change) (struct{}, error) {
		return struct{}{}, s.Update(ctx, server.Account(ctx), id, change)
	}))
	server.HandleAdmin(mux, "POST /api/admin/accounts/{id}/reset-password", logger, onAccount(func(ctx context.Context, id int64, _ struct{}) (map[string]string, error) {
		password, err := s.ResetPassword(ctx, id)
		return map[string]string{"password": password}, err
	}))
	server.HandleAdmin(mux, "DELETE /api/admin/accounts/{id}", logger, onAccount(func(ctx context.Context, id int64, _ struct{}) (struct{}, error) {
		return struct{}{}, s.Delete(ctx, server.Account(ctx), id, owners, removeFiles)
	}))
}
