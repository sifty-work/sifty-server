package main

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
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
	Login string `json:"login"`
}

func sessionCookieFor(r *http.Request, site, token string, life time.Duration) *http.Cookie {
	return &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, Secure: onSite(r, site), SameSite: http.SameSiteStrictMode, MaxAge: int(life.Seconds())}
}

func onSite(r *http.Request, site string) bool {
	return site != "" && strings.EqualFold(r.Host, site)
}

func hasSession(accounts *auth.Store) func(*http.Request) (bool, error) {
	return func(r *http.Request) (bool, error) {
		if tokenOf(r) == "" {
			return false, nil
		}
		_, err := accounts.Session(r.Context(), tokenOf(r))
		var refused apperr.Unauthorized
		if errors.As(err, &refused) {
			return false, nil
		}
		return err == nil, err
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
		address, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			address = r.RemoteAddr
		}
		if forwarded := r.Header.Get("X-Real-IP"); onSite(r, site) && address == "127.0.0.1" && net.ParseIP(forwarded) != nil {
			address = forwarded
		}
		token, err := accounts.SignIn(r.Context(), req.Login, req.Password, address)
		if err != nil {
			return signedIn{}, err
		}
		server.SetCookie(r, sessionCookieFor(r, site, token, cookieLife))
		return signedIn{Login: req.Login}, nil
	})
	server.Handle(mux, "GET /api/session", logger, func(r *http.Request, _ struct{}) (signedIn, error) {
		login, err := accounts.Session(r.Context(), tokenOf(r))
		return signedIn{Login: login}, err
	})
	server.Handle(mux, "DELETE /api/session", logger, func(r *http.Request, _ struct{}) (struct{}, error) {
		server.SetCookie(r, sessionCookieFor(r, site, "", -time.Second))
		return struct{}{}, accounts.SignOut(r.Context(), tokenOf(r))
	})
}
