package locate_test

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/locate"
)

type testCatalogue struct{ database *db.DB }

func (c testCatalogue) Vacancy(ctx context.Context, id int64) (locate.Vacancy, bool, error) {
	v, found, err := catalog.VacancyLinksOf(ctx, c.database, id)
	return locate.Vacancy{ID: v.ID, Title: v.Title, Company: v.Company, URL: v.URL, ApplyURL: v.ApplyURL}, found, err
}

func (c testCatalogue) AtAddress(ctx context.Context, host, path string) ([]locate.Hit, error) {
	found, err := catalog.AddressHits(ctx, c.database, host, path)
	hits := make([]locate.Hit, len(found))
	for i, h := range found {
		hits[i] = locate.Hit{Vacancy: locate.Vacancy{ID: h.ID, Title: h.Title, Company: h.Company}, Address: h.Address}
	}
	return hits, err
}

func (testCatalogue) VacancyExists() string { return catalog.VacancyExists }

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
	if err := locate.SetEmail(ctx, database, testCatalogue{database}, 2, "jobs@acme.example", time.Now()); err != nil {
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
		if got, err := locate.Addresses(ctx, database, testCatalogue{database}, c.vacancy); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: addresses = %q (%v), want %q", c.name, got, err, c.want)
		}
	}
	if _, err := locate.Addresses(ctx, database, testCatalogue{database}, 3); !errors.As(err, new(apperr.NotFound)) {
		t.Errorf("a vacancy that is gone: error %v, want not found", err)
	}
}
