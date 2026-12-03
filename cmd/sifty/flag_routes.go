package main

import (
	"log/slog"
	"net/http"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/server"
)

type flagsResp struct {
	Flags map[string]bool `json:"flags"`
}

type flagStates struct {
	Flags []features.FlagState `json:"flags"`
}

func registerFlags(mux *http.ServeMux, logger *slog.Logger, accounts *auth.Store, flags *features.Flags) {
	server.Handle(mux, "GET /api/flags", logger, func(r *http.Request, _ struct{}) (flagsResp, error) {
		who, err := hasSession(accounts)(r)
		if err != nil {
			return flagsResp{}, err
		}
		values, err := flags.For(r.Context(), who.Account)
		return flagsResp{values}, err
	})
	server.HandleAdmin(mux, "GET /api/admin/flags", logger, func(r *http.Request, _ struct{}) (flagStates, error) {
		states, err := flags.States(r.Context())
		return flagStates{states}, err
	})
	server.HandleAdmin(mux, "PATCH /api/admin/flags/{name}", logger, func(r *http.Request, change features.FlagChange) (struct{}, error) {
		return struct{}{}, flags.Set(r.Context(), r.PathValue("name"), change)
	})
}
