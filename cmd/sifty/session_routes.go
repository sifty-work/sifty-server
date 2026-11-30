package main

import (
	"log/slog"
	"net"
	"net/http"
	"time"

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

func sessionCookieFor(token string, life time.Duration) *http.Cookie {
	return &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: int(life.Seconds())}
}

func tokenOf(r *http.Request) string {
	if c, err := r.Cookie(sessionCookie); err == nil {
		return c.Value
	}
	return ""
}

func registerSession(mux *http.ServeMux, logger *slog.Logger, accounts *auth.Store) {
	server.Handle(mux, "POST /api/session", logger, func(r *http.Request, req signInReq) (signedIn, error) {
		address, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			address = r.RemoteAddr
		}
		token, err := accounts.SignIn(r.Context(), req.Login, req.Password, address)
		if err != nil {
			return signedIn{}, err
		}
		server.SetCookie(r, sessionCookieFor(token, cookieLife))
		return signedIn{Login: req.Login}, nil
	})
	server.Handle(mux, "GET /api/session", logger, func(r *http.Request, _ struct{}) (signedIn, error) {
		login, err := accounts.Session(r.Context(), tokenOf(r))
		return signedIn{Login: login}, err
	})
	server.Handle(mux, "DELETE /api/session", logger, func(r *http.Request, _ struct{}) (struct{}, error) {
		server.SetCookie(r, sessionCookieFor("", -time.Second))
		return struct{}{}, accounts.SignOut(r.Context(), tokenOf(r))
	})
}
