package main

import (
	"fmt"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/models"
)

func TestRelayHandsCallOnlyToItsAccount(t *testing.T) {
	base, broker, addSignedIn := newRelayServer(t)
	admin := cookieOf(base)
	grace := addSignedIn("grace")

	callAs(t, base, admin, "PATCH", "/api/account/models", map[string]any{
		"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini",
	})

	id, taken, _, err := broker.Park(harnessID, "shortlist_check", "openai", "gpt-4o-mini", true, models.Request{Prompt: "test"})
	if err != nil {
		t.Fatal(err)
	}

	if text, status := callAs(t, base, grace, "POST", fmt.Sprintf("/api/extension/model-calls/%d", id), map[string]any{"text": "stolen"}); status != 404 {
		t.Errorf("grace delivers harness call: got %d %s, want 404", status, text)
	}

	select {
	case <-taken:
		t.Error("harness call was taken by grace")
	default:
	}

	keySaved := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	if text, status := callAs(t, base, admin, "GET", "/api/extension/model-calls?waitSecs=1&keySavedAt="+keySaved, nil); status != 200 {
		t.Errorf("harness collects its own call: got %d %s, want 200", status, text)
	}

	select {
	case <-taken:
	case <-time.After(time.Second):
		t.Error("call not marked taken after harness collected it")
	}
}

func TestOneAccountsHeldCallsNeverStopAnother(t *testing.T) {
	t.Run("refused hold", func(t *testing.T) {
		base, broker, addSignedIn := newRelayServer(t)
		admin := cookieOf(base)
		grace := addSignedIn("grace")

		callAs(t, base, admin, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini",
		})
		callAs(t, base, grace, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini",
		})

		now := time.Now()
		keySaved1 := now.Add(-3 * time.Minute).UTC().Format(time.RFC3339)

		id, _, _, _ := broker.Park(harnessID, "shortlist_check", "openai", "gpt-4o-mini", true, models.Request{Prompt: "first"})
		callAs(t, base, admin, "GET", "/api/extension/model-calls?waitSecs=0&keySavedAt="+keySaved1, nil)
		callAs(t, base, admin, "POST", fmt.Sprintf("/api/extension/model-calls/%d", id), map[string]any{"failClass": "refused"})

		broker.Park(harnessID, "shortlist_check", "openai", "gpt-4o-mini", true, models.Request{Prompt: "account1"})

		keySaved2 := now.UTC().Format(time.RFC3339)
		start := time.Now()
		if text, status := callAs(t, base, grace, "GET", "/api/extension/model-calls?waitSecs=1&keySavedAt="+keySaved2, nil); status != 204 {
			t.Errorf("grace GET (no calls for grace): got %d %s, want 204", status, text)
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("grace GET took %v; should not block on harness refused state", elapsed)
		}
	})

	t.Run("rate limit hold", func(t *testing.T) {
		base, broker, addSignedIn := newRelayServer(t)
		admin := cookieOf(base)
		grace := addSignedIn("grace")

		callAs(t, base, admin, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini",
		})
		callAs(t, base, grace, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini",
		})

		now := time.Now()
		keySaved1 := now.UTC().Format(time.RFC3339)

		id, _, _, _ := broker.Park(harnessID, "shortlist_check", "openai", "gpt-4o-mini", true, models.Request{Prompt: "first"})
		callAs(t, base, admin, "GET", "/api/extension/model-calls?waitSecs=0&keySavedAt="+keySaved1, nil)
		callAs(t, base, admin, "POST", fmt.Sprintf("/api/extension/model-calls/%d", id), map[string]any{"failClass": "limit"})

		broker.Park(harnessID, "shortlist_check", "openai", "gpt-4o-mini", true, models.Request{Prompt: "account1-limited"})

		keySaved2 := now.UTC().Format(time.RFC3339)
		start := time.Now()
		if text, status := callAs(t, base, grace, "GET", "/api/extension/model-calls?waitSecs=1&keySavedAt="+keySaved2, nil); status != 204 {
			t.Errorf("grace GET (no calls for grace): got %d %s, want 204", status, text)
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("grace GET took %v; should not block on harness rate-limit state", elapsed)
		}
	})

	t.Run("bulk off user call delivered", func(t *testing.T) {
		base, broker, addSignedIn := newRelayServer(t)
		admin := cookieOf(base)
		grace := addSignedIn("grace")

		callAs(t, base, admin, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini", "allowPaidBulk": false,
		})
		callAs(t, base, grace, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini",
		})

		broker.Park(harnessID, "shortlist_check", "openai", "gpt-4o-mini", false, models.Request{Prompt: "user call"})

		keySaved := time.Now().UTC().Format(time.RFC3339)
		if text, status := callAs(t, base, admin, "GET", "/api/extension/model-calls?waitSecs=1&keySavedAt="+keySaved, nil); status != 200 {
			t.Errorf("harness user call delivered with bulk-off: got %d %s, want 200", status, text)
		}

		start := time.Now()
		if text, status := callAs(t, base, grace, "GET", "/api/extension/model-calls?waitSecs=1&keySavedAt="+keySaved, nil); status != 204 {
			t.Errorf("grace GET (no calls for grace): got %d %s, want 204", status, text)
		}
		if elapsed := time.Since(start); elapsed > 3*time.Second {
			t.Errorf("grace GET took %v; should not block on harness bulk-off state", elapsed)
		}
	})
}
