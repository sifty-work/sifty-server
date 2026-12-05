package formread_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
)

func openTestDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := d.Exec(`INSERT INTO account (id, login, password, created_at) VALUES (1, 'ada', 'x', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("add account: %v", err)
	}
	if _, err := d.Exec(`INSERT INTO vacancy (id, identity, title, company, url, apply_url, first_seen, last_seen) VALUES (1, '', 'Engineer', 'Acme', 'https://acme.example.test/jobs/1', '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("add vacancy: %v", err)
	}
	return d
}

func TestViewOfPastedFormAnswerJobStatus(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	subject := formread.JobSubject(1, 1)

	t.Run("queued job shows answering state", func(t *testing.T) {
		d := openTestDB(t)
		ctx := context.Background()
		if _, err := formread.Merge(ctx, d, 1, 1, "", []formread.Field{{ID: "pq1", Label: "What challenge did you overcome?", Kind: formread.KindLongText}}, now); err != nil {
			t.Fatalf("merge: %v", err)
		}
		if _, err := d.Exec(`INSERT INTO job (kind, subject, priority, state, attempts, not_before, progress, error, params, created, updated) VALUES (?, ?, 0, 'queued', 0, '2026-01-01T00:00:00Z', '{}', '', NULL, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			formread.AnswerKind, subject); err != nil {
			t.Fatalf("insert job: %v", err)
		}
		view, err := formread.ViewOf(ctx, d, 1, 1, false)
		if err != nil {
			t.Fatalf("ViewOf: %v", err)
		}
		if view.State != "answering" {
			t.Errorf("state = %q, want %q", view.State, "answering")
		}
		if view.Text != "Preparing answers…" {
			t.Errorf("text = %q, want %q", view.Text, "Preparing answers…")
		}
		if view.Action != "" {
			t.Errorf("action = %q, want empty", view.Action)
		}
	})

	t.Run("failed job shows unchecked state with reason", func(t *testing.T) {
		d := openTestDB(t)
		ctx := context.Background()
		reason := "No model provider configured"
		if _, err := formread.Merge(ctx, d, 1, 1, "", []formread.Field{{ID: "pq1", Label: "What challenge did you overcome?", Kind: formread.KindLongText}}, now); err != nil {
			t.Fatalf("merge: %v", err)
		}
		if _, err := d.Exec(`INSERT INTO job (kind, subject, priority, state, attempts, not_before, progress, error, params, created, updated) VALUES (?, ?, 0, 'failed', 1, '2026-01-01T00:00:00Z', '{}', ?, NULL, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			formread.AnswerKind, subject, reason); err != nil {
			t.Fatalf("insert job: %v", err)
		}
		view, err := formread.ViewOf(ctx, d, 1, 1, false)
		if err != nil {
			t.Fatalf("ViewOf: %v", err)
		}
		if view.State != "unchecked" {
			t.Errorf("state = %q, want %q", view.State, "unchecked")
		}
		if view.Text != reason {
			t.Errorf("text = %q, want %q", view.Text, reason)
		}
		if view.Action != "Retry preparation" {
			t.Errorf("action = %q, want %q", view.Action, "Retry preparation")
		}
	})

	t.Run("no answer job shows ready state", func(t *testing.T) {
		d := openTestDB(t)
		ctx := context.Background()
		if _, err := formread.Merge(ctx, d, 1, 1, "", []formread.Field{{ID: "pq1", Label: "What challenge did you overcome?", Kind: formread.KindLongText}}, now); err != nil {
			t.Fatalf("merge: %v", err)
		}
		view, err := formread.ViewOf(ctx, d, 1, 1, false)
		if err != nil {
			t.Fatalf("ViewOf: %v", err)
		}
		if view.State != "ready" {
			t.Errorf("state = %q, want %q", view.State, "ready")
		}
	})
}
