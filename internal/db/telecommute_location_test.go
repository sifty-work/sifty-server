package db_test

import (
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestTelecommuteLocationsAreStoredAsRemote(t *testing.T) {
	before := fstest.MapFS{}
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "045" {
			break
		}
		data, err := fs.ReadFile(db.Migrations, name)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		before[name] = &fstest.MapFile{Data: data}
	}

	cases := []struct {
		name     string
		id       int
		version  int
		location string
		want     string
	}{
		{"label with a country", 1, 3, "TELECOMMUTE · US", "Remote · US"},
		{"label alone", 2, 5, "TELECOMMUTE", "Remote"},
		{"already Remote", 3, 2, "Remote · DE", "Remote · DE"},
		{"other case and position", 4, 7, "Telecommute · Anywhere", "Telecommute · Anywhere"},
	}

	path := filepath.Join(t.TempDir(), "test.db")
	d, err := db.Open(path, before)
	if err != nil {
		t.Fatalf("open before: %v", err)
	}
	for _, c := range cases {
		if _, err := d.Exec(
			`INSERT INTO vacancy (id, identity, title, company, url, location, version, first_seen, last_seen)
			 VALUES (?, ?, 'Engineer', 'Acme', ?, ?, ?, '2024-01-01', '2024-01-01')`,
			c.id, "acme|engineer-"+c.name, "https://example.com/jobs/"+c.name, c.location, c.version,
		); err != nil {
			t.Fatalf("seed %s: %v", c.name, err)
		}
	}
	d.Close()

	d, err = db.Open(path, db.Migrations)
	if err != nil {
		t.Fatalf("open after: %v", err)
	}
	defer d.Close()

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var location string
			var version int
			if err := d.QueryRow(`SELECT location, version FROM vacancy WHERE id = ?`, c.id).Scan(&location, &version); err != nil {
				t.Fatal(err)
			}
			if location != c.want {
				t.Errorf("location = %q, want %q", location, c.want)
			}
			if version != c.version {
				t.Errorf("version = %d, want %d", version, c.version)
			}
		})
	}
}
