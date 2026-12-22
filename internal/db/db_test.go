package db_test

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/db"
)

func fixtureFS(files map[string]string) fs.FS {
	m := make(fstest.MapFS)
	for name, content := range files {
		m[name] = &fstest.MapFile{Data: []byte(content)}
	}
	return m
}

func TestUserVersionSetPerMigration(t *testing.T) {
	fsys := fixtureFS(map[string]string{
		"001_base.sql": "CREATE TABLE base (id INTEGER PRIMARY KEY);",
	})

	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, "test.db"), fsys)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer d.Close()

	if d.Version != 1 {
		t.Errorf("version: got %d, want 1", d.Version)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	fsys1 := fixtureFS(makeMigrations(3))
	d, err := db.Open(dbPath, fsys1)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	d.Close()

	fsys2 := fixtureFS(makeMigrations(1))
	_, err = db.Open(dbPath, fsys2)
	if err == nil {
		t.Fatal("opening a newer database should return an error")
	}
	if !strings.Contains(err.Error(), "newer version") {
		t.Errorf("error should mention 'newer version', got: %v", err)
	}
}

func TestFailingMigrationLeavesVersionUnchanged(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "test.db")

	fsys1 := fixtureFS(makeMigrations(1))
	d1, err := db.Open(dbPath, fsys1)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	d1.Close()

	fsys2 := fixtureFS(map[string]string{
		"001_base.sql":   fmt.Sprintf("CREATE TABLE IF NOT EXISTS m%d (id INTEGER PRIMARY KEY);", 1),
		"002_broken.sql": "THIS IS NOT VALID SQL;",
	})
	_, err = db.Open(dbPath, fsys2)
	if err == nil {
		t.Fatal("failing migration should return an error")
	}

	fsys3 := fixtureFS(makeMigrations(1))
	d3, err := db.Open(dbPath, fsys3)
	if err != nil {
		t.Fatalf("re-open after failure: %v", err)
	}
	defer d3.Close()
	if d3.Version != 1 {
		t.Errorf("version after failed migration: got %d, want 1", d3.Version)
	}
}

func makeMigrations(n int) map[string]string {
	out := make(map[string]string, n)
	for i := 1; i <= n; i++ {
		name := fmt.Sprintf("%03d_m%d.sql", i, i)
		out[name] = fmt.Sprintf("CREATE TABLE IF NOT EXISTS m%d (id INTEGER PRIMARY KEY);", i)
	}
	return out
}
