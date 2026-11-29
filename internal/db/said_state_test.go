package db_test

import (
	"testing"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestFactsTheUserToldSiftyBeforeTheStateColumnAreKept(t *testing.T) {
	d, path := openBefore(t, "038")
	if _, err := d.Exec(`INSERT INTO said (text, company, created_at) VALUES ('I speak Portuguese.', 'Acme', '2024-01-03T10:00:00Z')`); err != nil {
		t.Fatalf("seed: %v", err)
	}
	d.Close()

	d, err := db.Open(path, db.Migrations)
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
