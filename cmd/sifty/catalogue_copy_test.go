package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
)

func isolatedTemp(t *testing.T) string {
	t.Helper()
	tmp := filepath.Join(t.TempDir(), "tmp")
	if err := os.Mkdir(tmp, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	return tmp
}

func makeBackupArchive(t *testing.T, dir string) string {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := run(context.Background(), []string{"backup", "--data-dir", dir, "--out", archive}, io.Discard, io.Discard); err != nil {
		t.Fatalf("backup: %v", err)
	}
	return archive
}

func runCatalogueCopy(archive, out string) error {
	return run(context.Background(), []string{"catalogue-copy", archive, "--out", out}, io.Discard, io.Discard)
}

func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func mustExec(t *testing.T, d *db.DB, q string, args ...any) {
	t.Helper()
	if _, err := d.Exec(q, args...); err != nil {
		t.Fatalf("seed %q: %v", q, err)
	}
}

func personalTablesOf(t *testing.T, d *db.DB) []string {
	t.Helper()
	rows, err := d.Query(`SELECT name FROM pragma_table_list WHERE schema='main' AND type IN ('table','virtual') AND name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(db.SharedTables, name) {
			names = append(names, name)
		}
	}
	return names
}

func countRows(t *testing.T, d *db.DB, table string) int {
	t.Helper()
	var n int
	if err := d.QueryRow(`SELECT count(*) FROM "` + table + `"`).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func TestCatalogueCopyRemovesEveryPersonalMarker(t *testing.T) {
	tmp := isolatedTemp(t)
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}

	var markers []string
	mk := func(name string) string {
		m := "marker-" + name + "-7Q"
		markers = append(markers, m)
		return m
	}

	first := insertFullVacancy(t, d, "https://jobs.example.com/roles/1", "Platform Engineer", "Fernhill Labs")
	insertFullVacancy(t, d, "https://jobs.example.com/roles/2", "Data Engineer", "Stackworks")

	mustExec(t, d, `INSERT INTO account (id, login, password, created_at, email, address, network) VALUES (1, ?, ?, 'then', ?, ?, ?)`, mk("login"), mk("hash"), mk("email"), mk("address"), mk("network"))
	mustExec(t, d, `INSERT INTO account (id, login, password, created_at) VALUES (2, 'second-account', 'x', 'then')`)
	mustExec(t, d, `INSERT INTO session (token_hash, account_id, created_at, last_used_at) VALUES (CAST(? AS BLOB), 1, 'then', 'then')`, mk("token"))
	mustExec(t, d, `INSERT INTO account_identity (account, provider, subject, email, linked_at) VALUES (1, 'google', ?, ?, 'then')`, mk("subject"), mk("identity-email"))
	mustExec(t, d, `INSERT INTO account_setting (account, key, value) VALUES (1, ?, ?)`, mk("setting-key"), mk("setting-value"))
	mustExec(t, d, `INSERT INTO account_feature_flag (account, flag, enabled) VALUES (1, ?, 1)`, mk("account-flag"))
	mustExec(t, d, `INSERT INTO signup (email, token_hash, created_at, address, network) VALUES (?, CAST(? AS BLOB), 'then', ?, ?)`, mk("signup-email"), mk("signup-token"), mk("signup-address"), mk("signup-network"))
	mustExec(t, d, `INSERT INTO waitlist (email, joined_at, address, network) VALUES (?, 'then', ?, ?)`, mk("waitlist-email"), mk("waitlist-address"), mk("waitlist-network"))
	mustExec(t, d, `INSERT INTO profile (id, account, data) VALUES (1, 1, ?)`, `{"name":"`+mk("profile")+`"}`)
	mustExec(t, d, `INSERT INTO me (account, data) VALUES (1, ?)`, `{"displayName":"`+mk("me")+`"}`)
	mustExec(t, d, `INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'shortlist', ?, 'then')`, first, mk("decision"))
	mustExec(t, d, `INSERT INTO application (vacancy, applied_at, profile, profile_name) VALUES (?, 'then', 1, ?)`, first, mk("application"))
	mustExec(t, d, `INSERT INTO application_form (id, account, vacancy, url, system, state, reason, read_at, employer_text) VALUES (1, 1, ?, ?, 'page', 'read', ?, 'then', ?)`, first, mk("form-url"), mk("form-reason"), mk("form-text"))
	mustExec(t, d, `INSERT INTO application_field (form, key, position, label, kind, required, answer, source) VALUES (1, 'story', 0, ?, 'long_text', 1, ?, 'drafted')`, mk("field-label"), `["`+mk("field-answer")+`"]`)
	mustExec(t, d, `INSERT INTO answer_version (form, key, position, answer, source, created_at) VALUES (1, 'story', 1, ?, 'drafted', 'then')`, mk("answer-version"))
	mustExec(t, d, `INSERT INTO qa (question, answer, created_at, updated_at, account) VALUES (?, ?, 'then', 'then', 1)`, mk("qa-question"), mk("qa-answer"))
	mustExec(t, d, `INSERT INTO said (text, created_at, account) VALUES (?, 'then', 1)`, mk("said"))
	mustExec(t, d, `INSERT INTO document (id, name, kind, state, text, created_at, account) VALUES (1, ?, 'txt', 'ready', ?, 'then', 1)`, mk("document-name"), mk("document-text"))
	mustExec(t, d, `INSERT INTO proposal (document_id, field, value, quote, created_at) VALUES (1, 'skill', ?, ?, 'then')`, mk("proposal-value"), mk("proposal-quote"))
	mustExec(t, d, `INSERT INTO exclusion (account, kind, value, norm, created) VALUES (1, 'word', ?, ?, 'then')`, mk("exclusion-value"), mk("exclusion-norm"))
	mustExec(t, d, `INSERT INTO settings (key, value) VALUES (?, ?)`, mk("settings-key"), mk("settings-value"))
	mustExec(t, d, `INSERT INTO job (id, kind, subject, state, not_before, params, error, created, updated) VALUES (1, 'collect', ?, 'done', 'then', ?, ?, 'then', 'then')`, mk("job-subject"), mk("job-params"), mk("job-error"))
	mustExec(t, d, `INSERT INTO source_run (job_id, source, started, finished, status) VALUES (1, 'board-alpha', 'then', 'then', 'ok')`)
	mustExec(t, d, `INSERT INTO model_call (created_at, kind, background, provider, model, chars_in, tokens_in, chars_out, tokens_out, duration_ms, outcome, account) VALUES ('then', 'draft', 0, ?, 'm', 1, 1, 1, 1, 1, 'ok', 1)`, mk("model-provider"))
	mustExec(t, d, `INSERT INTO vacancy_seen (account, vacancy, seen_at) VALUES (1, ?, 'then')`, first)
	mustExec(t, d, `INSERT INTO shortlist_check (profile, vacancy, digest, result, created_at) VALUES (1, ?, ?, ?, 'then')`, first, mk("check-digest"), mk("check-result"))
	mustExec(t, d, `INSERT INTO fit (profile, vacancy, version, inputs, listing, state, score) VALUES (1, ?, 1, 1, 1, ?, 5)`, first, mk("fit-state"))
	mustExec(t, d, `CREATE TABLE later_personal (note TEXT)`)
	mustExec(t, d, `INSERT INTO later_personal (note) VALUES (?)`, mk("later-table"))
	d.Close()

	for name, content := range map[string]string{
		"sifty.yaml":               "port: 7373\n",
		"files/1/cv.txt":           mk("cv-file"),
		"files/1/notes/letter.txt": mk("letter-file"),
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	archive := makeBackupArchive(t, dir)
	var held []byte
	for _, data := range readArchive(t, archive) {
		held = append(held, data...)
	}
	for _, m := range markers {
		if !bytes.Contains(held, []byte(m)) {
			t.Fatalf("the backup does not hold %q, so the check below would prove nothing", m)
		}
	}

	out := filepath.Join(t.TempDir(), "copy")
	if err := runCatalogueCopy(archive, out); err != nil {
		t.Fatalf("catalogue-copy: %v", err)
	}

	err = filepath.WalkDir(out, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(out, path)
		if rel == filesDirName {
			t.Errorf("the copy holds a %s folder", filesDirName)
		}
		if strings.HasSuffix(rel, "-journal") || strings.HasSuffix(rel, "-wal") || strings.HasSuffix(rel, "-shm") {
			t.Errorf("the copy holds the side file %s", rel)
		}
		if e.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range markers {
			if bytes.Contains(data, []byte(m)) {
				t.Errorf("%s still holds %q", rel, m)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if left := entryNames(t, tmp); len(left) != 0 {
		t.Errorf("the temporary folder still holds %v", left)
	}

	copied, err := db.OpenCurrent(filepath.Join(out, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open the copy: %v", err)
	}
	defer copied.Close()
	var free int
	if err := copied.QueryRow(`PRAGMA freelist_count`).Scan(&free); err != nil || free != 0 {
		t.Errorf("freelist_count = %d (%v), want 0", free, err)
	}
	if n := countRows(t, copied, "vacancy"); n != 2 {
		t.Errorf("the copy holds %d vacancies, want the 2 shared ones", n)
	}
	tables := personalTablesOf(t, copied)
	if !slices.Contains(tables, "later_personal") || !slices.Contains(tables, "account") {
		t.Fatalf("personal tables found = %v, want the account table and the table added later among them", tables)
	}
	for _, table := range tables {
		if n := countRows(t, copied, table); n != 0 {
			t.Errorf("table %s holds %d rows in the copy, want 0", table, n)
		}
	}
}

type archiveEntry struct {
	name     string
	typeflag byte
	linkname string
	body     []byte
}

func buildArchive(t *testing.T, entries []archiveEntry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "built.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		flag := e.typeflag
		if flag == 0 {
			flag = tar.TypeReg
		}
		hdr := &tar.Header{Name: e.name, Typeflag: flag, Linkname: e.linkname, Mode: 0600}
		if flag == tar.TypeReg {
			hdr.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if flag == tar.TypeReg {
			if _, err := tw.Write(e.body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func databaseBytes(t *testing.T, userVersion int) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "made.db")
	d, err := db.Open(path, db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	if userVersion > 0 {
		mustExec(t, d, fmt.Sprintf("PRAGMA user_version = %d", userVersion))
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCatalogueCopyRejectsUnsafeArchivesAndCleansUpFailures(t *testing.T) {
	good := databaseBytes(t, 0)
	newer := databaseBytes(t, 99999)
	cases := []struct {
		name    string
		entries []archiveEntry
	}{
		{"an entry that climbs out of the folder", []archiveEntry{{name: "sifty.db", body: good}, {name: "../escape", body: []byte("x")}}},
		{"an absolute entry", []archiveEntry{{name: "sifty.db", body: good}, {name: "/etc/x", body: []byte("x")}}},
		{"an entry the backup never writes", []archiveEntry{{name: "sifty.db", body: good}, {name: "secrets.env", body: []byte("KEY=x")}}},
		{"a files entry that climbs out", []archiveEntry{{name: "sifty.db", body: good}, {name: "files/../../x", body: []byte("x")}}},
		{"a database that is a symbolic link", []archiveEntry{{name: "sifty.db", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"}}},
		{"no database", []archiveEntry{{name: "sifty.yaml", body: []byte("port: 7373\n")}}},
		{"a database that is not one", []archiveEntry{{name: "sifty.db", body: []byte("this is not a database, only text padded out to look like content")}}},
		{"a database written by a newer version", []archiveEntry{{name: "sifty.db", body: newer}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tmp := isolatedTemp(t)
			archive := buildArchive(t, c.entries)
			parent := t.TempDir()
			out := filepath.Join(parent, "copy")
			if err := runCatalogueCopy(archive, out); err == nil {
				t.Fatal("catalogue-copy accepted the archive, want an error")
			}
			if _, err := os.Lstat(out); !os.IsNotExist(err) {
				t.Errorf("the failed run left %s behind (%v)", out, err)
			}
			if left := entryNames(t, parent); len(left) != 0 {
				t.Errorf("the failed run wrote %v beside the target", left)
			}
			if left := entryNames(t, tmp); len(left) != 0 {
				t.Errorf("the failed run left %v in the temporary folder", left)
			}
		})
	}

	t.Run("a target that exists", func(t *testing.T) {
		tmp := isolatedTemp(t)
		archive := buildArchive(t, []archiveEntry{{name: "sifty.db", body: good}})
		out := filepath.Join(t.TempDir(), "copy")
		if err := os.Mkdir(out, 0700); err != nil {
			t.Fatal(err)
		}
		kept := filepath.Join(out, "keep.txt")
		if err := os.WriteFile(kept, []byte("mine"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := runCatalogueCopy(archive, out); err == nil {
			t.Fatal("catalogue-copy wrote into a folder that exists, want an error")
		}
		if data, err := os.ReadFile(kept); err != nil || string(data) != "mine" {
			t.Errorf("the existing file is now %q (%v), want it unchanged", data, err)
		}
		if names := entryNames(t, out); len(names) != 1 {
			t.Errorf("the existing folder now holds %v, want only keep.txt", names)
		}
		if left := entryNames(t, tmp); len(left) != 0 {
			t.Errorf("the refused run left %v in the temporary folder", left)
		}

		file := filepath.Join(t.TempDir(), "copy")
		if err := os.WriteFile(file, []byte("mine"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := runCatalogueCopy(archive, file); err == nil {
			t.Fatal("catalogue-copy replaced a file, want an error")
		}
		if data, err := os.ReadFile(file); err != nil || string(data) != "mine" {
			t.Errorf("the existing file is now %q (%v), want it unchanged", data, err)
		}
	})
}

func TestCatalogueCopyPreservesSharedCatalogueAndSettings(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	addHarnessAccount(t, d)
	one := insertFullVacancy(t, d, "https://jobs.example.com/roles/1", "Platform Engineer", "Fernhill Labs")
	two := insertFullVacancy(t, d, "https://jobs.example.com/roles/2", "Data Engineer", "Stackworks")
	mustExec(t, d, `INSERT INTO vacancy_source (vacancy_id, source, url, seen_at) VALUES (?, 'board-alpha', 'https://board.example.com/alpha/1', 'then')`, one)
	mustExec(t, d, `INSERT INTO employer_page (vacancy, url, system, way, searched_at) VALUES (?, 'https://careers.example.com/apply/1', 'page', 'search', 'then')`, one)
	mustExec(t, d, `INSERT INTO fact (vacancy, version, worker, kind, value, quote_start, quote_end, way, origin, worker_version) VALUES (?, 1, 'rules', 'warning', 'upfront-payment', 0, 12, 'rule', 'listing', 1)`, one)
	mustExec(t, d, `INSERT INTO fact (vacancy, version, worker, kind, value, quote_start, quote_end, way, origin, worker_version) VALUES (?, 1, 'rules', 'warning', 'unpaid-trial', 0, 8, 'rule', 'listing', 1)`, two)
	mustExec(t, d, `INSERT INTO application_form (id, account, vacancy, url, system, state, read_at) VALUES (1, 1, ?, 'https://careers.example.com/apply/1', 'page', 'read', 'then')`, one)
	mustExec(t, d, `INSERT INTO application_field (form, key, position, label, kind, required, answer, source) VALUES (1, 'story', 0, 'Story', 'long_text', 1, '["a drafted story"]', 'drafted')`)
	mustExec(t, d, `INSERT INTO answer_version (form, key, position, answer, source, created_at) VALUES (1, 'story', 1, '["a drafted story"]', 'drafted', 'then')`)
	d.Close()

	settings := "# invented settings the copy must keep\nport: 7373\ncollection:\n  auto: false\n  interval: 5h\n"
	sites := "# invented site descriptions the copy must keep\nsites: []\n"
	for name, content := range map[string]string{"sifty.yaml": settings, "vocab/sites.yaml": sites} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}

	archive := makeBackupArchive(t, dir)
	out := filepath.Join(t.TempDir(), "copy")
	if err := run(context.Background(), []string{"catalogue-copy", "--out", out, archive}, io.Discard, io.Discard); err != nil {
		t.Fatalf("catalogue-copy: %v", err)
	}

	for name, want := range map[string]string{"sifty.yaml": settings, "vocab/sites.yaml": sites} {
		got, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil || string(got) != want {
			t.Errorf("%s in the copy = %q (%v), want the bytes of the original", name, got, err)
		}
	}

	copied, err := db.OpenCurrent(filepath.Join(out, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open the copy: %v", err)
	}
	for _, table := range []string{"application_form", "application_field", "answer_version"} {
		if n := countRows(t, copied, table); n != 0 {
			t.Errorf("%s holds %d rows in the copy, want 0", table, n)
		}
	}
	for table, want := range map[string]int{"vacancy": 2, "employer_page": 1, "fact": 2} {
		if n := countRows(t, copied, table); n != want {
			t.Errorf("%s holds %d rows in the copy, want %d", table, n, want)
		}
	}
	copied.Close()

	serve := func(dataDir string) string {
		port, cancel := startServer(t, dataDir, true)
		t.Cleanup(cancel)
		return fmt.Sprintf("http://127.0.0.1:%d", port)
	}
	originalBase, copyBase := serve(dir), serve(out)
	dataOf := map[string]string{originalBase: dir, copyBase: out}
	shared := func(base string, id int64) map[string]any {
		if _, status := apiSend(t, "POST", base, fmt.Sprintf("/api/vacancies/%d/decision", id), map[string]any{"profile": 1, "from": "inbox", "to": "shortlist"}); status != http.StatusOK {
			t.Fatalf("shortlist vacancy %d: status %d", id, status)
		}
		probe, err := db.OpenCurrent(filepath.Join(dataOf[base], dbFileName), db.Migrations)
		if err != nil {
			t.Fatalf("open the data folder of %s: %v", base, err)
		}
		defer probe.Close()
		waitFor(t, 15*time.Second, func() bool {
			var active int
			probe.QueryRow(`SELECT count(*) FROM job WHERE state IN ('queued','running')`).Scan(&active)
			return active == 0
		})
		view, status := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d?profile=1", id))
		if status != http.StatusOK {
			t.Fatalf("vacancy %d: status %d, view %v", id, status, view)
		}
		return map[string]any{"title": view["title"], "company": view["company"], "sources": view["sources"], "warnings": view["warnings"], "actions": view["actions"]}
	}
	for _, id := range []int64{one, two} {
		want, got := shared(originalBase, id), shared(copyBase, id)
		if fmt.Sprint(want) != fmt.Sprint(got) {
			t.Errorf("vacancy %d in the copy = %v, want %v", id, got, want)
		}
		if id == one {
			if sources := fmt.Sprint(got["sources"]); !strings.Contains(sources, "board-alpha") {
				t.Errorf("sources of the first vacancy = %s, want the shared board-alpha source", sources)
			}
			if actions := fmt.Sprint(got["actions"]); !strings.Contains(actions, "https://careers.example.com/apply/1") {
				t.Errorf("actions of the first vacancy = %s, want the employer page", actions)
			}
			if warnings := fmt.Sprint(got["warnings"]); !strings.Contains(warnings, "upfront-payment") {
				t.Errorf("warnings of the first vacancy = %s, want the fact", warnings)
			}
		}
	}

	formOf := func(base string) ([]any, int) {
		form, status := apiGet(t, base, fmt.Sprintf("/api/vacancies/%d/application", one))
		fields, _ := form["fields"].([]any)
		return fields, status
	}
	if fields, status := formOf(originalBase); status != http.StatusOK || len(fields) == 0 {
		t.Fatalf("the original shows %d fields (status %d), want its drafted form: the check below would prove nothing", len(fields), status)
	}
	if fields, _ := formOf(copyBase); len(fields) != 0 {
		t.Errorf("the copy shows %d fields for the vacancy, want none", len(fields))
	}
}

func TestCatalogueCopyStartsWithoutAccountsAndNewAccountGetsFit(t *testing.T) {
	dir := t.TempDir()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	addHarnessAccount(t, d)
	insertFullVacancy(t, d, "https://jobs.example.com/roles/1", "Platform Engineer", "Fernhill Labs")
	insertFullVacancy(t, d, "https://jobs.example.com/roles/2", "Data Engineer", "Stackworks")
	d.Close()

	archive := makeBackupArchive(t, dir)
	out := filepath.Join(t.TempDir(), "copy")
	if err := runCatalogueCopy(archive, out); err != nil {
		t.Fatalf("catalogue-copy: %v", err)
	}

	copied, err := db.OpenCurrent(filepath.Join(out, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open the copy: %v", err)
	}
	if n := countRows(t, copied, "account"); n != 0 {
		t.Fatalf("the copy holds %d accounts, want none", n)
	}
	copied.Close()

	if err := runAccount(t, out, testPassword+"\n"+testPassword+"\n", "add", "ada"); err != nil {
		t.Fatalf("account add on the copy: %v", err)
	}
	port, cancel := startServerBare(t, out, true, io.Discard)
	t.Cleanup(cancel)
	host := fmt.Sprintf("127.0.0.1:%d", port)
	base := "http://" + host

	body, resp := sessionCall(t, "POST", base, signInReq{Login: "ada", Password: testPassword}, nil)
	if resp.StatusCode != http.StatusOK || body["login"] != "ada" {
		t.Fatalf("sign in = %d %v, want 200 with the login", resp.StatusCode, body)
	}
	for _, c := range resp.Cookies() {
		if c.Name == auth.SessionCookie {
			harnessKeys.Store(host, c)
		}
	}

	profiles, _ := apiGet(t, base, "/api/profiles")
	items, _ := profiles["profiles"].([]any)
	if len(items) == 0 {
		t.Fatalf("the new account has no profile: %v", profiles)
	}
	id := int64(items[0].(map[string]any)["id"].(float64))
	if _, status := apiSend(t, "PATCH", base, fmt.Sprintf("/api/profiles/%d", id), map[string]any{"targetRoles": []string{"Engineer"}}); status != http.StatusOK {
		t.Fatalf("set the target roles: status %d", status)
	}

	waitFor(t, 15*time.Second, func() bool {
		list, _ := apiGet(t, base, fmt.Sprintf("/api/vacancies?profile=%d", id))
		rows, _ := list["rows"].([]any)
		if len(rows) != 2 {
			return false
		}
		for _, r := range rows {
			fit, _ := r.(map[string]any)["fit"].(map[string]any)
			if fit["score"] == nil {
				return false
			}
		}
		return true
	})
}
