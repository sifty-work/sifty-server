package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/server"
)

const sessionCookie = "sifty_session"

const cookieLife = 400 * 24 * time.Hour

type signInReq struct {
	Login    string `json:"login"`
	Password string `json:"password"`
}

type signedIn struct {
	Login              string `json:"login"`
	Admin              bool   `json:"admin,omitempty"`
	MustChangePassword bool   `json:"mustChangePassword,omitempty"`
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

func registerSession(mux *http.ServeMux, logger *slog.Logger, accounts *auth.Store, site string) {
	server.Handle(mux, "POST /api/session", logger, func(r *http.Request, req signInReq) (signedIn, error) {
		token, err := accounts.SignIn(r.Context(), req.Login, req.Password, clientAddress(r, site))
		if err != nil {
			return signedIn{}, err
		}
		server.SetCookie(r, sessionCookieFor(r, site, token, cookieLife))
		return signedIn{Login: req.Login}, nil
	})
	server.Handle(mux, "GET /api/session", logger, func(r *http.Request, _ struct{}) (signedIn, error) {
		who, login, err := accounts.Session(r.Context(), tokenOf(r))
		return signedIn{Login: login, Admin: who.Admin, MustChangePassword: who.Temporary}, err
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
	server.Handle(mux, "POST /api/access-requests", logger, func(r *http.Request, req auth.AccessRequest) (struct{}, error) {
		return struct{}{}, accounts.Request(r.Context(), req, clientAddress(r, site))
	})
	server.Handle(mux, "DELETE /api/session", logger, func(r *http.Request, _ struct{}) (struct{}, error) {
		server.SetCookie(r, sessionCookieFor(r, site, "", -time.Second))
		return struct{}{}, accounts.SignOut(r.Context(), tokenOf(r))
	})
}

type accountList struct {
	Accounts []auth.Account `json:"accounts"`
}

type approveReq struct {
	Models bool `json:"models"`
}

func onAccount[Req, Resp any](do func(context.Context, int64, Req) (Resp, error)) func(*http.Request, Req) (Resp, error) {
	return func(r *http.Request, req Req) (Resp, error) {
		id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
		return do(r.Context(), id, req)
	}
}

func registerAdmin(mux *http.ServeMux, logger *slog.Logger, accounts *auth.Store, filesDir string) {
	server.HandleAdmin(mux, "GET /api/admin/requests", logger, func(r *http.Request, _ struct{}) (accountList, error) {
		list, err := accounts.List(r.Context(), true, 0)
		return accountList{list}, err
	})
	server.HandleAdmin(mux, "POST /api/admin/requests/{id}/approve", logger, onAccount(func(ctx context.Context, id int64, req approveReq) (struct{}, error) {
		return struct{}{}, accounts.Approve(ctx, id, req.Models)
	}))
	server.HandleAdmin(mux, "POST /api/admin/requests/{id}/decline", logger, onAccount(func(ctx context.Context, id int64, _ struct{}) (struct{}, error) {
		return struct{}{}, accounts.Decline(ctx, id)
	}))
	server.HandleAdmin(mux, "GET /api/admin/accounts", logger, func(r *http.Request, _ struct{}) (accountList, error) {
		list, err := accounts.List(r.Context(), false, server.Account(r.Context()))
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
		err := accounts.Delete(ctx, server.Account(ctx), id)
		if err == nil {
			if err := os.RemoveAll(filepath.Join(filesDir, strconv.FormatInt(id, 10))); err != nil {
				logger.Warn("account files not removed", "account", id, "err", err)
			}
		}
		return struct{}{}, err
	}))
}
