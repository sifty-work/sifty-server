package server

import (
	"net/http"

	"github.com/sifty-works/sifty-server/internal/config"
)

type VersionResp struct {
	Version    string `json:"version"`
	API        string `json:"api"`
	Collecting bool   `json:"collecting"`

	Controller     *config.ControllerConfig `json:"controller,omitempty"`
	SignIn         []string                 `json:"signIn"`
	SignInMessages map[string]string        `json:"signInMessages,omitempty"`
}

func VersionHandler(version, api string, collecting func() bool, providers func() []string, messages map[string]string, controller func() config.ControllerConfig) func(*http.Request, struct{}) (VersionResp, error) {
	return func(*http.Request, struct{}) (VersionResp, error) {
		resp := VersionResp{Version: version, API: api, Collecting: collecting != nil && collecting(), SignIn: providers()}
		if len(resp.SignIn) > 0 {
			resp.SignInMessages = messages
		}
		if c := controller(); c.Name != "" || c.Address != "" || c.Email != "" {
			resp.Controller = &c
		}
		return resp, nil
	}
}
