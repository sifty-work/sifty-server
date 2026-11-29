package db_test

import (
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestMigrationKeepsEverySavedAnswerAndLetsItsVacancyGo(t *testing.T) {
	before := fstest.MapFS{}
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "041" {
			break
		}
		data, err := fs.ReadFile(db.Migrations, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		before[name] = &fstest.MapFile{Data: data}
	}

	path := filepath.Join(t.TempDir(), "test.db")
	d, err := db.Open(path, before)
	if err != nil {
		t.Fatalf("open before: %v", err)
	}
	for _, q := range []string{
		`INSERT INTO qa (id, question, answer, company, created_at, updated_at) VALUES
		 (1, 'Why do you want to work here?', 'I like the product.', 'Acme', '2024-01-01T00:00:00Z', '2024-01-02T00:00:00Z'),
		 (2, 'Why do you want to work here?', 'I like the team.', '', '2024-01-03T00:00:00Z', '2024-01-04T00:00:00Z'),
		 (3, 'Notice period?', 'Two weeks.', 'Globex', '2024-01-05T00:00:00Z', '2024-01-05T00:00:00Z')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	d.Close()

	d, err = db.Open(path, db.Migrations)
	if err != nil {
		t.Fatalf("open after: %v", err)
	}
	defer d.Close()

	type row struct{ question, answer, company, created, updated string }
	want := map[int]row{
		1: {"Why do you want to work here?", "I like the product.", "Acme", "2024-01-01T00:00:00Z", "2024-01-02T00:00:00Z"},
		2: {"Why do you want to work here?", "I like the team.", "", "2024-01-03T00:00:00Z", "2024-01-04T00:00:00Z"},
		3: {"Notice period?", "Two weeks.", "Globex", "2024-01-05T00:00:00Z", "2024-01-05T00:00:00Z"},
	}
	check := func(stage string, vacancies map[int]any) {
		t.Helper()
		for id, w := range want {
			var got row
			var vacancy any
			if err := d.QueryRow(`SELECT question, answer, company, created_at, updated_at, vacancy FROM qa WHERE id=?`, id).
				Scan(&got.question, &got.answer, &got.company, &got.created, &got.updated, &vacancy); err != nil {
				t.Fatalf("%s: answer %d: %v", stage, id, err)
			}
			if got != w {
				t.Errorf("%s: answer %d = %+v, want %+v", stage, id, got, w)
			}
			if vacancy != vacancies[id] {
				t.Errorf("%s: answer %d vacancy = %v, want %v", stage, id, vacancy, vacancies[id])
			}
		}
	}
	check("after the migration", map[int]any{})

	if _, err := d.Exec(`INSERT INTO vacancy (id, identity, title, company, url, first_seen, last_seen)
		VALUES (7, 'a|b', 'Engineer', 'Acme', 'https://example.com/jobs/7', '2024-01-01', '2024-01-01')`); err != nil {
		t.Fatalf("seed vacancy: %v", err)
	}
	if _, err := d.Exec(`UPDATE qa SET vacancy=7 WHERE id=1`); err != nil {
		t.Fatalf("point at vacancy: %v", err)
	}
	check("pointing at a vacancy", map[int]any{1: int64(7)})
	if _, err := d.Exec(`DELETE FROM vacancy WHERE id=7`); err != nil {
		t.Fatalf("delete vacancy: %v", err)
	}
	check("after the vacancy is deleted", map[int]any{})
}
