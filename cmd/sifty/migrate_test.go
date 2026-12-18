package main

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
)

const migrationsBehind = 3

func olderMigrations(t *testing.T) fstest.MapFS {
	t.Helper()
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	older := fstest.MapFS{}
	for _, name := range names[:len(names)-migrationsBehind] {
		data, err := fs.ReadFile(db.Migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		older[name] = &fstest.MapFile{Data: data}
	}
	return older
}

func olderDataFolder(t *testing.T) (dir string, version int) {
	t.Helper()
	dir = t.TempDir()
	d, err := db.Open(filepath.Join(dir, dbFileName), olderMigrations(t))
	if err != nil {
		t.Fatalf("open older database: %v", err)
	}
	version = d.Version
	d.Close()
	return dir, version
}

func storedVersion(t *testing.T, dir string) int {
	t.Helper()
	sqldb, err := sql.Open("sqlite", filepath.Join(dir, dbFileName))
	if err != nil {
		t.Fatal(err)
	}
	defer sqldb.Close()
	var v int
	if err := sqldb.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func backupFiles(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "backups", "sifty-*.db"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestServeRefusesADatabaseThatNeedsMigrating(t *testing.T) {
	dir, version := olderDataFolder(t)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var stderr bytes.Buffer
	err := run(ctx, []string{"serve", "--data-dir", dir, "--port", "0", "--offline"}, io.Discard, &stderr)

	if err == nil || ctx.Err() != nil {
		t.Fatal("serve should refuse a database that needs migrating")
	}
	if !strings.Contains(stderr.String(), "sifty migrate --data-dir "+dir) {
		t.Errorf("serve message should name the migrate command and folder, stderr: %q", stderr.String())
	}
	if got := storedVersion(t, dir); got != version {
		t.Errorf("user_version after refused serve: got %d, want %d", got, version)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); err == nil {
		t.Error("refused serve made a backup")
	}
}

func TestAccountCommandsRefuseADatabaseThatNeedsMigrating(t *testing.T) {
	dir, version := olderDataFolder(t)
	for _, cmd := range []string{"add", "password"} {
		err := runAccount(t, dir, "a long enough password\na long enough password\n", cmd, "ada")
		if err == nil || !strings.Contains(err.Error(), "sifty migrate --data-dir "+dir) {
			t.Errorf("account %s on an outdated database: %v, want a refusal naming sifty migrate", cmd, err)
		}
	}
	if got := storedVersion(t, dir); got != version {
		t.Errorf("user_version after refused account commands: got %d, want %d", got, version)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); err == nil {
		t.Error("refused account commands made a backup")
	}
}

func TestMigrateBacksUpThenBringsTheDatabaseUpToDate(t *testing.T) {
	dir, version := olderDataFolder(t)
	latest := storedVersionOf(t)

	var stdout bytes.Buffer
	if err := run(context.Background(), []string{"migrate", "--data-dir", dir}, &stdout, io.Discard); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	backups := backupFiles(t, dir)
	if len(backups) != 1 {
		t.Fatalf("backups after migrate: got %v, want one", backups)
	}
	sqldb, err := sql.Open("sqlite", backups[0])
	if err != nil {
		t.Fatal(err)
	}
	var backed int
	err = sqldb.QueryRow("PRAGMA user_version").Scan(&backed)
	sqldb.Close()
	if err != nil || backed != version {
		t.Errorf("backup user_version = %d (%v), want the version before migrating, %d", backed, err, version)
	}
	if !strings.Contains(stdout.String(), "backup backups/"+filepath.Base(backups[0])) {
		t.Errorf("migrate output should name the backup, got %q", stdout.String())
	}
	if got := storedVersion(t, dir); got != latest || latest <= version {
		t.Errorf("user_version after migrate: got %d, want latest %d (was %d)", got, latest, version)
	}

	stdout.Reset()
	if err := run(context.Background(), []string{"migrate", "--data-dir", dir}, &stdout, io.Discard); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	if !strings.Contains(stdout.String(), "The database is up to date.") {
		t.Errorf("second migrate output: %q", stdout.String())
	}
	if again := backupFiles(t, dir); len(again) != 1 {
		t.Errorf("second migrate wrote a backup: %v", again)
	}
}

func storedVersionOf(t *testing.T) int {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	return d.Version
}

func TestMigrateIsRefusedWhileAServerHoldsTheFolder(t *testing.T) {
	dir, version := olderDataFolder(t)
	lock, err := acquireLock(filepath.Join(dir, lockFileName))
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()

	var stderr bytes.Buffer
	err = run(context.Background(), []string{"migrate", "--data-dir", dir}, io.Discard, &stderr)

	if err == nil {
		t.Fatal("migrate should be refused while the folder is held")
	}
	if !strings.Contains(stderr.String(), "Another Sifty is already running") {
		t.Errorf("migrate message: %q", stderr.String())
	}
	if got := storedVersion(t, dir); got != version {
		t.Errorf("user_version after refused migrate: got %d, want %d", got, version)
	}
	if _, err := os.Stat(filepath.Join(dir, "backups")); err == nil {
		t.Error("refused migrate made a backup")
	}
}
