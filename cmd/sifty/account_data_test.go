package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
)

func openBefore(t *testing.T, dir, version string) *db.DB {
	t.Helper()
	before := fstest.MapFS{}
	names, _ := fs.Glob(db.Migrations, "*.sql")
	for _, name := range names {
		if name >= version {
			break
		}
		data, _ := fs.ReadFile(db.Migrations, name)
		before[name] = &fstest.MapFile{Data: data}
	}
	d, err := db.Open(filepath.Join(dir, dbFileName), before)
	if err != nil {
		t.Fatalf("open the fixture before %s: %v", version, err)
	}
	return d
}

func openAt049(t *testing.T, dir string, accounts bool) *db.DB {
	t.Helper()
	d := openBefore(t, dir, "050")
	const at = `'2026-01-01T00:00:00Z'`
	seed := []string{
		`UPDATE me SET data='{"displayName":"Ada Example"}' WHERE id=1`,
		`INSERT INTO profile (id, data) VALUES (2, '{"name":"Second"}')`,
		`INSERT INTO settings (key, value) VALUES ('active_profile', '2')`,
		`INSERT INTO document (id, name, kind, state, cv, text, created_at) VALUES (1, 'cv.pdf', 'pdf', 'ready', 1, 'Go', ` + at + `)`,
		`INSERT INTO document (id, name, kind, state, text, address_key, created_at) VALUES (2, 'page', 'text', 'ready', 'Rust', 'a', ` + at + `)`,
		`INSERT INTO qa (question, answer, created_at, updated_at) VALUES ('Notice period?', 'One month', ` + at + `, ` + at + `)`,
		`INSERT INTO said (text, original, state, created_at) VALUES ('I write Go', 'I write Go', 'kept', ` + at + `)`,
		`INSERT INTO exclusion (kind, value, norm, created) VALUES ('word', 'spam', 'spam', ` + at + `)`,
		`INSERT INTO vacancy (id, identity, title, company, url, first_seen, last_seen) VALUES (1, 'a|b', 'Engineer', 'Acme', 'https://example.com/jobs/1', ` + at + `, ` + at + `)`,
		`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, 1, 'shortlist', '', ` + at + `)`,
		`INSERT INTO fit (profile, vacancy, version, inputs, listing, state, score) VALUES (1, 1, 1, 1, 1, 'scored', 70), (2, 1, 1, 1, 1, 'scored', 60)`,
		`INSERT INTO shortlist_check (profile, vacancy, digest, result, created_at) VALUES (2, 1, 'd', '{}', ` + at + `)`,
		`INSERT INTO proposal (document_id, field, value, quote, created_at) VALUES (1, 'skill', 'Go', 'Go', ` + at + `)`,
	}
	if accounts {
		seed = append([]string{`INSERT INTO account (id, login, password, created_at) VALUES (1, 'ada', 'x', ` + at + `), (2, 'grace', 'x', ` + at + `)`}, seed...)
	}
	for _, q := range seed {
		if _, err := d.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	return d
}

func scalar(t *testing.T, d *db.DB, query string) string {
	t.Helper()
	var v sql.NullString
	if err := d.QueryRow(query).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v.String
}

func startAndStop(t *testing.T, dir string) *db.DB {
	t.Helper()
	_, cancel := startServerBare(t, dir, true, io.Discard)
	cancel()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d
}

func TestPersonalRowsGoToTheLowestAccountAtStart(t *testing.T) {
	dir := t.TempDir()
	seed := openAt049(t, dir, true)
	children := `SELECT (SELECT count(*) FROM decision) || '/' || (SELECT count(*) FROM fit) || '/' || (SELECT count(*) FROM shortlist_check) || '/' || (SELECT count(*) FROM proposal)
		|| '/' || (SELECT group_concat(id) FROM profile) || '/' || (SELECT group_concat(id) FROM document)`
	before := scalar(t, seed, children)
	seed.Close()

	d := startAndStop(t, dir)
	for _, table := range []string{"me", "profile", "document", "qa", "said", "exclusion"} {
		if got := scalar(t, d, `SELECT count(*) FROM `+table+` WHERE account IS NOT 1`); got != "0" {
			t.Errorf("%s: %s rows not owned by the lower account", table, got)
		}
	}
	if got := scalar(t, d, `SELECT (SELECT value FROM account_setting WHERE account=1 AND key='active_profile') || (SELECT count(*) FROM settings WHERE key='active_profile')`); got != "20" {
		t.Errorf("active profile of the lower account and instance-wide settings left = %q, want 20", got)
	}
	if after := scalar(t, d, children); after != before {
		t.Errorf("children and ids after the start = %s, want %s", after, before)
	}

	d.Exec(`UPDATE profile SET account=2 WHERE id=2`)
	d.Exec(`UPDATE document SET account=2 WHERE id=2`)
	d.Close()
	d = startAndStop(t, dir)
	if got := scalar(t, d, `SELECT (SELECT account FROM profile WHERE id=2) || '/' || (SELECT account FROM document WHERE id=2) || '/' || (SELECT account FROM profile WHERE id=1)`); got != "2/2/1" {
		t.Errorf("owners after a second start = %s, want 2/2/1", got)
	}
	if after := scalar(t, d, children); after != before {
		t.Errorf("children and ids after a second start = %s, want %s", after, before)
	}
}

func TestStartWithPersonalRowsAndNoAccountIsRefusedUntilOneIsMade(t *testing.T) {
	dir := t.TempDir()
	openAt049(t, dir, false).Close()

	var stderr bytes.Buffer
	ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	err := run(ctx, []string{"serve", "--data-dir", dir, "--port", "0"}, io.Discard, &stderr)
	if err == nil || !strings.Contains(stderr.String(), "Create an account first: sifty account add <login>") {
		t.Fatalf("start without an account = %v, stderr %q, want the refusal that names the command", err, stderr.String())
	}
	d, _ := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if got := scalar(t, d, `SELECT count(*) FROM profile WHERE account IS NOT NULL`); got != "0" {
		t.Errorf("%s profiles were given an owner by the refused start", got)
	}
	d.Close()

	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "ada"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	d = startAndStop(t, dir)
	if got := scalar(t, d, `SELECT count(*) FROM profile WHERE account IS NOT (SELECT id FROM account WHERE login='ada')`) + scalar(t, d, `SELECT count(*) FROM profile`); got != "02" {
		t.Errorf("profiles not owned by the new account and all profiles = %s, want 0 and 2: the old ones and no extra Default", got)
	}
}

func TestAnAccountSeesOnlyItsOwnProfileData(t *testing.T) {
	dir := t.TempDir()
	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "grace"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	port, cancel := startServer(t, dir, true)
	defer cancel()
	host := fmt.Sprintf("127.0.0.1:%d", port)
	key, _ := harnessKeys.Load(host)
	ada := key.(*http.Cookie)
	_, signedIn := sessionCall(t, "POST", "http://"+host, signInReq{Login: "grace", Password: testPassword}, nil)
	grace := signedIn.Cookies()[0]
	call := func(who *http.Cookie, method, path string, body any) (string, int) {
		resp := siteSend(t, method, port, path, host, nil, body, who)
		text, _ := io.ReadAll(resp.Body)
		return string(text), resp.StatusCode
	}
	d, _ := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	defer d.Close()

	call(ada, "PATCH", "/api/me", map[string]any{"displayName": "Ada Example"})
	call(ada, "POST", "/api/profiles", map[string]any{"name": "Research"})
	call(ada, "POST", "/api/documents", map[string]any{"name": "notes", "text": "Go developer"})
	call(ada, "POST", "/api/qa", map[string]any{"question": "Notice period?", "answer": "One month"})
	call(ada, "POST", "/api/exclusions", map[string]any{"kind": "word", "value": "crypto"})
	for _, login := range []string{"harness", "grace"} {
		d.Exec(`INSERT INTO said (account, text, original, state, created_at) SELECT id, 'said by ' || login, '', 'kept', '2026-01-01T00:00:00Z' FROM account WHERE login=?`, login)
		d.Exec(`INSERT INTO document (account, name, kind, state, text, address_key, created_at) SELECT id, 'cv.pdf', 'pdf', 'ready', '', 'same', '2026-01-01T00:00:00Z' FROM account WHERE login=?`, login)
	}
	pages := []string{"/api/me", "/api/profiles", "/api/documents", "/api/qa", "/api/exclusions", "/api/said?state=kept"}
	shown := func(who *http.Cookie) string {
		var all strings.Builder
		for _, p := range pages {
			text, _ := call(who, "GET", p, nil)
			all.WriteString(text)
		}
		return all.String()
	}
	mine := shown(ada)
	if got := shown(grace); strings.Contains(got, "Ada") || strings.Contains(got, "Research") || strings.Contains(got, "notes") || strings.Contains(got, "Notice") || strings.Contains(got, "crypto") || strings.Contains(got, "said by harness") || strings.Count(got, `"name":"Default"`) != 1 || !strings.Contains(got, "said by grace") {
		t.Errorf("the second account sees %s, want an empty Default profile and its own rows only", got)
	}
	doc, profile := scalar(t, d, `SELECT id FROM document WHERE name='notes'`), scalar(t, d, `SELECT id FROM profile WHERE data LIKE '%Research%'`)
	qa := scalar(t, d, `SELECT id FROM qa`)
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"GET", "/api/documents/" + doc + "/text", nil}, {"PATCH", "/api/documents/" + doc, map[string]any{"cv": true}}, {"DELETE", "/api/documents/" + doc, nil},
		{"GET", "/api/profiles/" + profile, nil}, {"PATCH", "/api/profiles/" + profile, map[string]any{"name": "taken"}}, {"DELETE", "/api/profiles/" + profile, nil},
		{"PUT", "/api/active-profile", map[string]any{"id": json.Number(profile)}}, {"DELETE", "/api/qa", map[string]any{"id": json.Number(qa)}},
	} {
		if body, status := call(grace, c.method, c.path, c.body); status != 404 {
			t.Errorf("%s %s by the second account = %d %s, want 404", c.method, c.path, status, body)
		}
	}
	if got := shown(ada); got != mine {
		t.Errorf("the first account's rows changed after the second account's attempts:\n%s\nwas\n%s", got, mine)
	}

	for login, who := range map[string]*http.Cookie{"harness": ada, "grace": grace} {
		call(who, "POST", "/api/exclusions", map[string]any{"kind": "word", "value": "crypto"})
		pdf := scalar(t, d, `SELECT id FROM document WHERE kind='pdf' AND account=(SELECT id FROM account WHERE login='`+login+`')`)
		if body, status := call(who, "PATCH", "/api/documents/"+pdf, map[string]any{"cv": true}); status != 200 {
			t.Errorf("marking the CV = %d %s, want 200 for each account", status, body)
		}
	}
	if got := scalar(t, d, `SELECT (SELECT count(*) FROM document WHERE cv=1) || (SELECT count(*) FROM exclusion WHERE norm='crypto')`); got != "22" {
		t.Errorf("marked CVs and exclusions of one word = %s, want 2 and 2", got)
	}
}
