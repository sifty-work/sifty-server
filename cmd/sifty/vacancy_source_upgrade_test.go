package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
)

const lastMigrationBeforeBrowserCollection = 68

func migrationsUpTo(t *testing.T, last int) fstest.MapFS {
	t.Helper()
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	upTo := fstest.MapFS{}
	for _, name := range names {
		number, err := strconv.Atoi(strings.SplitN(name, "_", 2)[0])
		if err != nil || number > last {
			continue
		}
		data, err := fs.ReadFile(db.Migrations, name)
		if err != nil {
			t.Fatal(err)
		}
		upTo[name] = &fstest.MapFile{Data: data}
	}
	return upTo
}

type vacancyLink struct {
	vacancy         int64
	source, url, at string
	missed          int
}

func vacancyLinks(t *testing.T, d *db.DB) []vacancyLink {
	t.Helper()
	rows, err := d.Query(`SELECT vacancy_id, source, url, seen_at, missed FROM vacancy_source ORDER BY url, source`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []vacancyLink
	for rows.Next() {
		var l vacancyLink
		if err := rows.Scan(&l.vacancy, &l.source, &l.url, &l.at, &l.missed); err != nil {
			t.Fatal(err)
		}
		out = append(out, l)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestUpgradeKeepsEveryVacancyLinkAndLetsASecondSourceListTheSameVacancy(t *testing.T) {
	const (
		adaFeed   = "https://feeds.example.com/ada.xml"
		graceFeed = "https://feeds.example.com/grace.xml"
		ownOnly   = "https://jobs.shared.example/roles/42"
		dropped   = "https://jobs.shared.example/roles/43"
		seenAt    = "2026-12-10T08:00:00Z"
		roles     = `{"name":"Default","targetRoles":["Platform Engineer","Data Analyst"]}`
		described = "Run the platform that every team builds on."
	)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte("collection:\n  auto: false\n"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(filepath.Join(dir, dbFileName), migrationsUpTo(t, lastMigrationBeforeBrowserCollection))
	if err != nil {
		t.Fatalf("open a database at migration %d: %v", lastMigrationBeforeBrowserCollection, err)
	}
	if d.Version != lastMigrationBeforeBrowserCollection {
		d.Close()
		t.Fatalf("the older database is at migration %d, want %d", d.Version, lastMigrationBeforeBrowserCollection)
	}
	accounts := auth.New(d, time.Now)
	held := map[string]string{"ada": adaFeed, "grace": graceFeed}
	for _, login := range []string{"ada", "grace"} {
		id, err := accounts.Add(context.Background(), login, testPassword)
		if err != nil {
			t.Fatalf("add %s: %v", login, err)
		}
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{`INSERT INTO profile (account, data) VALUES (?, ?)`, []any{id, roles}},
			{`INSERT INTO source (account, key, name, url, enabled, added_at) VALUES (?, ?, '', ?, 1, ?)`, []any{id, held[login], held[login], seenAt}},
		} {
			if _, err := d.Exec(q.sql, q.args...); err != nil {
				t.Fatalf("seed %s: %v", login, err)
			}
		}
	}
	if _, err := d.Exec(`UPDATE account SET role = 'member' WHERE login = 'grace'`); err != nil {
		t.Fatal(err)
	}
	for _, v := range []struct {
		address, title string
		missed         int
	}{{ownOnly, "Platform Engineer", 0}, {dropped, "Data Analyst", 2}} {
		res, err := d.Exec(`INSERT INTO vacancy (identity, title, company, url, first_seen, last_seen, own_sources_only) VALUES (?, ?, 'Acme', ?, ?, ?, 1)`,
			listing.Identity("Acme", v.title), v.title, v.address, seenAt, seenAt)
		if err != nil {
			t.Fatalf("seed the vacancy %s: %v", v.address, err)
		}
		id, _ := res.LastInsertId()
		if _, err := d.Exec(`INSERT INTO vacancy_fts (rowid, title, tags, text) VALUES (?, ?, '', '')`, id, listing.FTSNorm(v.title)); err != nil {
			t.Fatalf("seed the search index of %s: %v", v.address, err)
		}
		if _, err := d.Exec(`INSERT INTO vacancy_source (vacancy_id, source, url, seen_at, missed) VALUES (?, ?, ?, ?, ?)`, id, adaFeed, v.address, seenAt, v.missed); err != nil {
			t.Fatalf("seed the link of %s: %v", v.address, err)
		}
	}
	before := vacancyLinks(t, d)
	d.Close()

	var stderr bytes.Buffer
	if err := run(context.Background(), []string{"migrate", "--data-dir", dir}, io.Discard, &stderr); err != nil {
		t.Fatalf("migrate: %v %s", err, stderr.String())
	}
	d, err = db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	after := vacancyLinks(t, d)
	d.Close()
	if !slices.Equal(after, before) {
		t.Fatalf("the vacancies' links to their sources after the upgrade = %+v, want every one kept as it was %+v", after, before)
	}

	listed := recorded{url: graceFeed, status: 200, contentType: feedType,
		body: rssFeed(rssItem(ownOnly, "Platform Engineer", "Acme", described))}
	port, cancel := startServerBare(t, dir, true, io.Discard, "--replay", writeReplay(t, listed))
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	signIn := func(login string) *http.Cookie {
		t.Helper()
		cookie, status, text := signInAs(t, base, login, testPassword)
		if status != 200 {
			t.Fatalf("%s signing in after the upgrade = %d %s, want 200", login, status, text)
		}
		return cookie
	}
	ada, grace := signIn("ada"), signIn("grace")

	inbox := listAs(t, base, ada, "")
	if !slices.Equal(inbox.titles, []string{"Platform Engineer"}) {
		t.Errorf("after the upgrade the Inbox of the account whose source listed the vacancies = %v, want only Platform Engineer", inbox.titles)
	}
	if got := unlistedOf(t, base, ada); !slices.Equal(got, []string{"Data Analyst"}) {
		t.Errorf("after the upgrade the vacancies shown as no longer listed = %v, want Data Analyst", got)
	}
	if got := listAs(t, base, grace, "").titles; len(got) != 0 {
		t.Errorf("after the upgrade the Inbox of an account whose sources never listed the vacancies = %v, want it empty", got)
	}

	collectAs(t, base, dir, grace)
	fromAda, fromGrace := listAs(t, base, ada, ""), listAs(t, base, grace, "")
	if id := fromAda.ids["Platform Engineer"]; id == 0 || fromGrace.ids["Platform Engineer"] != id {
		t.Errorf("after the member's own source listed the same vacancy on the upgraded data, the Inbox: administrator %v, member %v, want the same stored vacancy in both", fromAda.ids, fromGrace.ids)
	}
	d, err = db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var stored int
	d.QueryRow(`SELECT COUNT(*) FROM vacancy WHERE url = ?`, ownOnly).Scan(&stored)
	if stored != 1 {
		t.Errorf("the catalogue holds %d vacancies for %s, listed by two accounts' sources, want 1", stored, ownOnly)
	}
}

func unlistedOf(t *testing.T, base string, who *http.Cookie) []string {
	t.Helper()
	text, status := callAs(t, base, who, "GET", "/api/vacancies?includeUnlisted=true", nil)
	var out struct {
		Rows []struct {
			Title    string `json:"title"`
			Unlisted bool   `json:"unlisted"`
		} `json:"rows"`
	}
	if status != 200 || json.Unmarshal([]byte(text), &out) != nil {
		t.Fatalf("GET /api/vacancies?includeUnlisted=true = %d %s, want 200", status, text)
	}
	var unlisted []string
	for _, r := range out.Rows {
		if r.Unlisted {
			unlisted = append(unlisted, r.Title)
		}
	}
	slices.Sort(unlisted)
	return unlisted
}
