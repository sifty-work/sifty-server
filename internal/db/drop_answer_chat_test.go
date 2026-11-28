package db_test

import (
	"io/fs"
	"path/filepath"
	"slices"
	"testing"
	"testing/fstest"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestDroppingAnswerChatKeepsTheUsersMessagesAsTheirWords(t *testing.T) {
	before := fstest.MapFS{}
	names, err := fs.Glob(db.Migrations, "*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name >= "035" {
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
		`INSERT INTO vacancy (id, identity, title, company, url, first_seen, last_seen)
		 VALUES (1, 'a|b', 'Engineer', 'Acme', 'https://example.com/jobs/1', '2024-01-01', '2024-01-01')`,
		`INSERT INTO vacancy (id, identity, title, company, url, first_seen, last_seen)
		 VALUES (2, 'c|d', 'Analyst', 'Globex', 'https://example.com/jobs/2', '2024-01-01', '2024-01-01')`,
		`INSERT INTO application_form (vacancy, url, state, read_at) VALUES (1, 'https://example.com/apply/1', 'read', '2024-01-02')`,
		`INSERT INTO application_form (vacancy, url, state, read_at) VALUES (2, 'https://example.com/apply/2', 'read', '2024-01-02')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (1, 1, 'user', 'I led the ledger migration.', '2024-01-03T10:00:00Z')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (1, 2, 'model', 'Made it shorter.', '2024-01-03T10:00:01Z')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (1, 3, 'user', 'Already kept words.', '2024-01-03T10:01:00Z')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (2, 1, 'user', 'I speak Portuguese.', '2024-01-04T10:00:00Z')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (1, 4, 'user', '> Q: Why this team?
> A: Old answer.

I mentored two engineers.', '2024-01-03T10:02:00Z')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (1, 5, 'user', 'Yes. I also led the billing migration.', '2024-01-03T10:03:00Z')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (1, 6, 'user', '> 5 years of Go in production.
Happy to relocate.', '2024-01-03T10:04:00Z')`,
		`INSERT INTO answer_chat (form, position, role, text, created_at) VALUES (1, 7, 'user', '> Q: Why this role?
> A: first paragraph
> second paragraph

My own text.', '2024-01-03T10:05:00Z')`,
		`INSERT INTO said (text, company, created_at) VALUES ('My own text.', 'Acme', '2024-01-03T10:05:00Z')`,
		`INSERT INTO said (text, company, created_at) VALUES ('Yes.', 'Acme', '2024-01-03T10:03:00Z')`,
		`INSERT INTO said (text, company, created_at) VALUES ('I mentored two engineers.', 'Acme', '2024-01-03T10:02:00Z')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) VALUES (1, 'story', 0, 'Story', 'long_text', 1, '["My own text."]', 'user')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) VALUES (1, 'team', 1, 'Team', 'long_text', 0, '["Sifty text."]', 'drafted')`,
		`INSERT INTO application_field (form, key, position, label, kind, required) VALUES (1, 'empty', 2, 'Empty', 'long_text', 0)`,
		`INSERT INTO said (text, company, created_at) VALUES ('Already kept words.', 'Acme', '2024-01-03T10:01:00Z')`,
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

	rows, err := d.Query(`SELECT text, company, created_at FROM said ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var text, company, at string
		rows.Scan(&text, &company, &at)
		got = append(got, text+"|"+company+"|"+at)
	}
	want := []string{
		"My own text.|Acme|2024-01-03T10:05:00Z",
		"Yes.|Acme|2024-01-03T10:03:00Z",
		"I mentored two engineers.|Acme|2024-01-03T10:02:00Z",
		"Already kept words.|Acme|2024-01-03T10:01:00Z",
		"I led the ledger migration.|Acme|2024-01-03T10:00:00Z",
		"Yes. I also led the billing migration.|Acme|2024-01-03T10:03:00Z",
		"> 5 years of Go in production.\nHappy to relocate.|Acme|2024-01-03T10:04:00Z",
		"I speak Portuguese.|Globex|2024-01-04T10:00:00Z",
	}
	if len(got) != len(want) {
		t.Fatalf("kept words = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("kept word %d = %q, want %q", i, got[i], want[i])
		}
	}
	vrows, err := d.Query(`SELECT key, answer, source FROM answer_version ORDER BY key, position`)
	if err != nil {
		t.Fatal(err)
	}
	defer vrows.Close()
	var versions []string
	for vrows.Next() {
		var key, answer, source string
		vrows.Scan(&key, &answer, &source)
		versions = append(versions, key+"|"+answer+"|"+source)
	}
	if wantVersions := []string{`story|["My own text."]|user`, `team|["Sifty text."]|drafted`}; !slices.Equal(versions, wantVersions) {
		t.Errorf("backfilled versions = %q, want %q", versions, wantVersions)
	}
	var tables int
	d.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='answer_chat'`).Scan(&tables)
	if tables != 0 {
		t.Errorf("answer_chat still exists")
	}
}
