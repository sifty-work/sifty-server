package main

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
)

func relayMux(broker *relayBroker) *http.ServeMux {
	mux := http.NewServeMux()
	registerRelayRoutes(mux, nil, broker)
	return mux
}

func relayDo(mux *http.ServeMux, accountID int64, method, path, body string) *httptest.ResponseRecorder {
	var br io.Reader
	if body != "" {
		br = strings.NewReader(body)
	}
	r := httptest.NewRequest(method, path, br)
	r.Header.Set("Content-Type", "application/json")
	r = r.WithContext(server.WithAccount(r.Context(), accountID))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w
}

func TestRelayHandsCallOnlyToItsAccount(t *testing.T) {
	broker := newRelayBroker(time.Now)
	mux := relayMux(broker)

	id, taken, _, err := broker.Park(1, "shortlist_check", "openai", "gpt-4o-mini", true, models.Request{Prompt: "test"})
	if err != nil {
		t.Fatal(err)
	}

	w := relayDo(mux, 2, "POST", fmt.Sprintf("/api/extension/model-calls/%d", id), `{"text":"stolen"}`)
	if w.Code != http.StatusNotFound {
		t.Errorf("account 2 delivers account 1 call: got %d, want 404", w.Code)
	}

	select {
	case <-taken:
		t.Error("account 1 call was taken by account 2")
	default:
	}

	keySaved := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	w = relayDo(mux, 1, "GET", "/api/extension/model-calls?keySavedAt="+keySaved, "")
	if w.Code != http.StatusOK {
		t.Errorf("account 1 collects its own call: got %d %s, want 200", w.Code, w.Body.String())
	}

	select {
	case <-taken:
	case <-time.After(time.Second):
		t.Error("call not marked taken after account 1 collected it")
	}
}

func TestAccountBackgroundStopsAtAccountDailyLimit(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	if _, err = database.ExecContext(context.Background(),
		`INSERT INTO account (id, login, password, created_at) VALUES (1, 'tester', 'x', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	today := time.Now().UTC().Format("2006-01-02")
	for range 2 {
		_, err = database.ExecContext(context.Background(),
			`INSERT INTO model_call (created_at,kind,background,provider,model,chars_in,tokens_in,chars_out,tokens_out,duration_ms,outcome,vacancy_id,account) VALUES (?,?,1,?,?,0,0,0,0,0,'ok',NULL,1)`,
			today+"T12:00:00Z", "shortlist_check", "openai", "gpt-4o-mini")
		if err != nil {
			t.Fatal(err)
		}
	}

	p := filepath.Join(t.TempDir(), "sifty.yaml")
	store, _, err := config.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	gate := models.NewGate(database, store, false, nil, nil)
	defer gate.Stop(context.Background())

	broker := newRelayBroker(time.Now)
	gate.SetBroker(broker, func(_ context.Context, _ int64) (string, string, bool, int, error) {
		return "openai", "gpt-4o-mini", true, 2, nil
	})

	m := models.NewRelayModel(1, "shortlist_check", "openai", "gpt-4o-mini", true, true, 2, sql.NullInt64{}, broker, gate)
	_, relayErr := m.Complete(context.Background(), models.Request{Prompt: "over limit"})
	we, ok := relayErr.(models.WaitError)
	if !ok {
		t.Fatalf("background relay at daily limit: got %v (%T), want WaitError", relayErr, relayErr)
	}
	if time.Until(we.RetryAfter) < time.Hour {
		t.Errorf("WaitError.RetryAfter = %v; want end of day, not a short retry (got timeout instead of limit)", we.RetryAfter)
	}
}

func TestOneAccountsHeldCallsNeverStopAnother(t *testing.T) {
	broker := newRelayBroker(time.Now)
	mux := relayMux(broker)

	broker.recordOutcome(1, "refused")
	now := time.Now()
	broker.mu.Lock()
	if ks, ok := broker.keyStates[1]; ok {
		ks.keySavedAt = func() *time.Time { t := now.Add(-3 * time.Minute); return &t }()
		ks.lastSeen = now.Add(-10 * time.Second)
	}
	broker.mu.Unlock()

	keySaved1 := now.Add(-3 * time.Minute).UTC().Format(time.RFC3339)
	w := relayDo(mux, 1, "GET", "/api/extension/model-calls?waitSecs=1&keySavedAt="+keySaved1, "")
	if w.Code != http.StatusNoContent {
		t.Errorf("held account 1 GET: got %d, want 204", w.Code)
	}

	_, parkedCh, _, _ := broker.Park(1, "shortlist_check", "openai", "gpt-4o-mini", true, models.Request{Prompt: "account1"})

	keySaved2 := now.UTC().Format(time.RFC3339)
	start := time.Now()
	w = relayDo(mux, 2, "GET", "/api/extension/model-calls?waitSecs=1&keySavedAt="+keySaved2, "")
	elapsed := time.Since(start)
	if w.Code != http.StatusNoContent {
		t.Errorf("account 2 GET (no calls for 2): got %d, want 204", w.Code)
	}
	if elapsed > 3*time.Second {
		t.Errorf("account 2 GET took %v; should not block on account 1 state", elapsed)
	}

	select {
	case <-parkedCh:
		t.Error("account 1 parked call was taken while account 1 is held")
	default:
	}
}
