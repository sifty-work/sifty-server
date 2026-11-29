package main

import (
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/runner"
)

func TestCurrenciesOfTheProfileEditorAreTheCurrenciesFitConverts(t *testing.T) {
	d := openTestDB(t)
	base := newRouteServer(t, d, runner.New(d, nil, time.Now, slog.Default()))
	ref, status := apiGet(t, base, "/api/reference")
	if status != 200 {
		t.Fatalf("GET /api/reference: status %d", status)
	}
	options, _ := ref["options"].(map[string]any)
	var got, want []string
	for _, o := range options["currencies"].([]any) {
		got = append(got, o.(map[string]any)["value"].(string))
	}
	for _, c := range config.Currencies {
		want = append(want, c.Code)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("currencies offered to the user %v, currencies Fit converts %v", got, want)
	}
}
