package auth

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
)

func TestSessionEndsThirtyDaysAfterItsLastUse(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	now := time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)
	store := New(database, func() time.Time { return now })
	ctx := context.Background()
	if _, err := store.Add(ctx, "ada", "correct horse battery"); err != nil {
		t.Fatal(err)
	}
	used, err := store.SignIn(ctx, "ada", "correct horse battery", "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	idle, err := store.SignIn(ctx, "ada", "correct horse battery", "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}

	now = now.Add(29 * 24 * time.Hour)
	if _, _, _, err := store.Session(ctx, used); err != nil {
		t.Fatalf("session on day 29: %v", err)
	}
	now = now.Add(24 * time.Hour)
	if _, _, _, err := store.Session(ctx, idle); !errors.As(err, new(apperr.Unauthorized)) {
		t.Errorf("session not used for 30 days: got %v, want unauthorized", err)
	}
	now = now.Add(28 * 24 * time.Hour)
	if _, login, _, err := store.Session(ctx, used); err != nil || login != "ada" {
		t.Errorf("session used on day 29, read on day 58: got %q, %v, want ada", login, err)
	}
}
