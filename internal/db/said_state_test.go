package db_test

import (
	"io/fs"
	"path/filepath"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestFactsTheUserToldSiftyBeforeTheStateColumnAreKept(t *testing.T) {
	before := fstest.MapFS{}
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "038" {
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
	if _, err := d.Exec(`INSERT INTO said (text, company, created_at) VALUES ('I speak Portuguese.', 'Acme', '2024-01-03T10:00:00Z')`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	d.Close()

	d, err = db.Open(path, db.Migrations)
	if err != nil {
		t.Fatalf("open after: %v", err)
	}
	defer d.Close()
	var text, state, original string
	if err := d.QueryRow(`SELECT text, state, original FROM said`).Scan(&text, &state, &original); err != nil {
		t.Fatal(err)
	}
	if state != "kept" || original != text {
		t.Errorf("an earlier fact has state %q and original %q, want kept and its own text", state, original)
	}
}
