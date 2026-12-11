package features

import (
	"log/slog"
	"net/http"

	"github.com/sifty-works/sifty-server/internal/server"
)

type flagsResp struct {
	Flags map[string]bool `json:"flags"`
}

type flagStates struct {
	Flags []FlagState `json:"flags"`
}

func RegisterRoutes(mux *http.ServeMux, logger *slog.Logger, flags *Flags, session func(*http.Request) (server.Who, error)) {
	server.Handle(mux, "GET /api/flags", logger, func(r *http.Request, _ struct{}) (flagsResp, error) {
		who, err := session(r)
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
	server.HandleAdmin(mux, "PATCH /api/admin/flags/{name}", logger, func(r *http.Request, change FlagChange) (struct{}, error) {
		return struct{}{}, flags.Set(r.Context(), r.PathValue("name"), change)
	})
}
