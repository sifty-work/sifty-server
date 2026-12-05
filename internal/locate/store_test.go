package locate_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/source"
)

func TestAddressesGiveTheFoundPageThenTheApplyAddressThenTheListing(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()
	for _, id := range []string{"1", "2"} {
		if _, err := database.Exec(`INSERT INTO vacancy (id, identity, title, company, url, apply_url, first_seen, last_seen) VALUES (?, ?, 'Platform Engineer', 'Acme Labs', ?, ?, '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
			id, "board-"+id, "https://board.example/jobs/"+id, "https://ats.example/acme/"+id+"/apply"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := database.Exec(`INSERT INTO employer_page (vacancy, url, system, way, searched_at) VALUES (1, 'https://careers.acme.example/jobs/1', 'page', 'web', '2026-01-02T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if err := locate.SetEmail(ctx, database, 2, "jobs@acme.example", time.Now()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		vacancy int64
		want    []string
	}{
		{"a found page comes first", 1, []string{"https://careers.acme.example/jobs/1", "https://ats.example/acme/1/apply", "https://board.example/jobs/1"}},
		{"an e-mail found instead of a page adds no address", 2, []string{"https://ats.example/acme/2/apply", "https://board.example/jobs/2"}},
	} {
		if got, err := locate.Addresses(ctx, database, c.vacancy); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: addresses = %q (%v), want %q", c.name, got, err, c.want)
		}
	}
	if _, err := locate.Addresses(ctx, database, 3); !errors.As(err, new(apperr.NotFound)) {
		t.Errorf("a vacancy that is gone: error %v, want not found", err)
	}
}

func TestFindVacancyByATSIdentity(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	ctx := context.Background()

	if _, err := database.Exec(
		`INSERT INTO account (id, login, password, created_at) VALUES (1, 'tester@example.test', 'x', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(
		`INSERT INTO profile (id, account) VALUES (1, 1)`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(
		`INSERT INTO vacancy (id, identity, title, company, url, apply_url, first_seen, last_seen)
		 VALUES (1, 'greenhouse/acme/123', 'Product Manager', 'Acme', 'https://boards.greenhouse.io/acme/jobs/123', 'https://boards.greenhouse.io/acme/jobs/123', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(
		`INSERT INTO decision (profile, vacancy, stage, decided_at) VALUES (1, 1, 'shortlist', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if _, err := database.Exec(
		`INSERT INTO vacancy_seen (account, vacancy, seen_at) VALUES (1, 1, '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}

	identity := func(s string) (string, error) { return s, nil }

	for _, tc := range []struct {
		name   string
		page   string
		wantID int64
	}{
		{
			name:   "job-boards host matches the same vacancy by ATS identity",
			page:   "https://job-boards.greenhouse.io/acme/jobs/123",
			wantID: 1,
		},
		{
			name:   "different board name does not match",
			page:   "https://job-boards.greenhouse.io/other/jobs/123",
			wantID: 0,
		},
		{
			name:   "different job id does not match",
			page:   "https://job-boards.greenhouse.io/acme/jobs/124",
			wantID: 0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := locate.FindVacancy(ctx, database, identity, source.ATSIdentity, 1, tc.page)
			if err != nil {
				t.Fatalf("FindVacancy: %v", err)
			}
			if got.ID != tc.wantID {
				t.Errorf("vacancy ID = %d, want %d", got.ID, tc.wantID)
			}
		})
	}

	t.Run("no match when account has no profile decision on the vacancy", func(t *testing.T) {
		got, err := locate.FindVacancy(ctx, database, identity, source.ATSIdentity, 2, "https://job-boards.greenhouse.io/acme/jobs/123")
		if err != nil {
			t.Fatalf("FindVacancy: %v", err)
		}
		if got.ID != 0 {
			t.Errorf("vacancy ID = %d, want 0 (no match for account without decisions)", got.ID)
		}
	})

	t.Run("address match also refused without account visibility", func(t *testing.T) {
		got, err := locate.FindVacancy(ctx, database, identity, source.ATSIdentity, 2, "https://boards.greenhouse.io/acme/jobs/123")
		if err != nil {
			t.Fatalf("FindVacancy: %v", err)
		}
		if got.ID != 0 {
			t.Errorf("vacancy ID = %d, want 0 (step 1 must also check account visibility)", got.ID)
		}
	})

	t.Run("ATS match also refused without account visibility", func(t *testing.T) {
		got, err := locate.FindVacancy(ctx, database, identity, source.ATSIdentity, 2, "https://job-boards.greenhouse.io/acme/jobs/123")
		if err != nil {
			t.Fatalf("FindVacancy: %v", err)
		}
		if got.ID != 0 {
			t.Errorf("vacancy ID = %d, want 0 (ATS step must also check account visibility)", got.ID)
		}
	})
}
