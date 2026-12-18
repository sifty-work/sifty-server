package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
)

func TestMigrateGivesEveryAccountItsOwnCopyOfTheInstanceSources(t *testing.T) {
	const (
		blocked = "https://quiet.example.net/team"
		plain   = "https://initech.example/blog"
	)
	dir, _ := olderDataFolder(t)
	d, err := db.Open(filepath.Join(dir, dbFileName), olderMigrations(t))
	if err != nil {
		t.Fatal(err)
	}
	accounts := auth.New(d, time.Now)
	for _, login := range []string{"ada", "grace"} {
		id, err := accounts.Add(context.Background(), login, testPassword)
		if err != nil {
			t.Fatalf("add %s: %v", login, err)
		}
		if _, err := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Default"}')`, id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Exec(`UPDATE account SET role = 'member' WHERE login = 'grace'`); err != nil {
		t.Fatal(err)
	}
	d.Close()

	settingsPath := filepath.Join(dir, "sifty.yaml")
	settings := fmt.Sprintf("precise_reading: false\nsources:\n  - {url: %s}\n  - {url: %s, enabled: false}\n  - {url: %s}\n  - {url: %s}\n", acmeBoard, orbitBoard, plain, blocked)
	if err := os.WriteFile(settingsPath, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	replay := writeReplay(t,
		greenhouseBoard("acme", "Acme", boardJob("acme", 1, "Platform Engineer")),
		greenhouseBoard("orbit", "Orbit", boardJob("orbit", 2, "Payments Engineer")),
		htmlPage(plain, "Initech blog", "News"),
		refusedPage(blocked))
	migrate := func() {
		t.Helper()
		var stderr bytes.Buffer
		if err := run(context.Background(), []string{"migrate", "--data-dir", dir, "--replay", replay}, io.Discard, &stderr); err != nil {
			t.Fatalf("migrate: %v %s", err, stderr.String())
		}
	}
	listed := func() map[string]string {
		t.Helper()
		port, cancel := startServerBare(t, dir, true, io.Discard)
		defer cancel()
		base := fmt.Sprintf("http://127.0.0.1:%d", port)
		out := map[string]string{}
		for _, login := range []string{"ada", "grace", "hedy"} {
			cookie, status, _ := signInAs(t, base, login, testPassword)
			if status != 200 && login == "hedy" {
				_, cookie = makeMember(t, base, dir, login, false)
			} else if status != 200 {
				t.Fatalf("signing %s in = %d", login, status)
			}
			var held []string
			for _, s := range sourcesOf(t, base, cookie) {
				held = append(held, fmt.Sprintf("%s %v", s.URL, s.Enabled))
			}
			slices.Sort(held)
			out[login] = strings.Join(held, ", ")
		}
		return out
	}

	migrate()
	file, _ := os.ReadFile(settingsPath)
	if strings.Contains(string(file), "sources") || !strings.Contains(string(file), "precise_reading: false") {
		t.Errorf("the settings file after the move:\n%s\nwant no sources and the other settings kept", file)
	}
	want := map[string]string{
		"ada":   fmt.Sprintf("%s true, %s false, %s true", acmeBoard, orbitBoard, blocked),
		"grace": fmt.Sprintf("%s false, %s false, %s false", acmeBoard, orbitBoard, blocked),
		"hedy":  fmt.Sprintf("%s false, %s false, %s false", acmeBoard, orbitBoard, blocked),
	}
	got := listed()
	for login, w := range want {
		if got[login] != w {
			t.Errorf("%s's sources after the move = %q, want %q", login, got[login], w)
		}
	}

	migrate()
	again, _ := os.ReadFile(settingsPath)
	if !bytes.Equal(again, file) {
		t.Errorf("a second migrate changed the settings file:\n%s\nwas\n%s", again, file)
	}
	if after := listed(); !maps.Equal(after, got) {
		t.Errorf("the sources after a second migrate = %v, want them unchanged %v", after, got)
	}
}
