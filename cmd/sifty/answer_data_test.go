package main

import (
	"context"
	"log/slog"
	"net/http"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/answer"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

func TestAnswersUseTheActiveProfileCompensationAndTheLegalName(t *testing.T) {
	d := openTestDB(t)
	base := newRouteServer(t, d, runner.New(d, nil, time.Now, slog.Default()))
	send := func(method, path string, payload any) map[string]any {
		t.Helper()
		out, status := apiSend(t, method, base, path, payload)
		if status != http.StatusOK {
			t.Fatalf("%s %s: status %d: %v", method, path, status, out)
		}
		return out
	}
	send(http.MethodPatch, "/api/me", map[string]any{"legalName": "Rowan Quill", "displayName": "Ro"})
	send(http.MethodPatch, "/api/profiles/1", map[string]any{"compensation": map[string]any{"cashMin": 50000, "cashTarget": 60000, "currency": "EUR", "period": "year"}})
	second := send(http.MethodPost, "/api/profiles", map[string]any{"name": "Second"})
	id := int64(second["id"].(float64))
	send(http.MethodPatch, "/api/profiles/2", map[string]any{"compensation": map[string]any{"cashMin": 4000, "cashTarget": 5000, "currency": "USD", "period": "month"}})
	send(http.MethodPut, "/api/active-profile", map[string]any{"id": id})
	send(http.MethodPost, "/api/qa", map[string]any{"question": "Why do you want to work here?", "answer": "I like the product."})

	out, err := answer.Coded{Data: answerData{d}}.Answer(server.WithAccount(context.Background(), harnessID), answer.Vacancy{}, formread.Form{Fields: []formread.Field{
		{ID: "salary", Label: "Salary expectations", Kind: "short_text"},
		{ID: "name", Label: "Full name", Kind: "short_text"},
		{ID: "why", Label: "Why do you want to work here?", Kind: "long_text"},
		{ID: "gender", Label: "Gender", Kind: "choice", Options: []string{"Female", "Male"}},
	}}, nil)
	if err != nil {
		t.Fatalf("answer: %v", err)
	}
	for id, want := range map[string]string{"salary": "5000 USD per month", "name": "Rowan Quill", "why": "I like the product."} {
		if got := out[id].Values; len(got) != 1 || got[0] != want {
			t.Errorf("%s = %v, want %q", id, got, want)
		}
	}
	if got := out["gender"]; got.ExtensionKey == "" || len(got.Values) != 0 {
		t.Errorf("gender: want ExtensionKey set and no server values, got key=%q values=%v", got.ExtensionKey, got.Values)
	}
}
