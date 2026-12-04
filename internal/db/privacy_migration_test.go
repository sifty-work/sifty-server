package db_test

import (
	"slices"
	"testing"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestPrivacyMigrationDeletesSensitiveQAAndFormAnswers(t *testing.T) {
	d, path := openBefore(t, "062")
	now := "2024-01-01T00:00:00Z"

	for _, q := range []string{
		`INSERT INTO account (id, login, password, created_at) VALUES (1, 'tester@example.test', 'x', '` + now + `')`,
		`INSERT INTO vacancy (id, identity, title, company, url, first_seen, last_seen)
		 VALUES (1, 'a|1', 'Engineer', 'Acme', 'https://jobs.example.test/1', '` + now + `', '` + now + `')`,
		`INSERT INTO application_form (id, account, vacancy, url, system, state, read_at)
		 VALUES (1, 1, 1, 'https://jobs.example.test/1/apply', 'greenhouse', 'read', '` + now + `')`,

		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source)
		 VALUES (1, 'racial', 0, 'Racial identity', 'choice', 0, '["Asian"]', 'user')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source)
		 VALUES (1, 'disabled', 1, 'Are you disabled?', 'choice', 0, '["Yes"]', 'user')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source)
		 VALUES (1, 'convicted', 2, 'Have you been convicted?', 'yes_no', 0, '["No"]', 'user')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source)
		 VALUES (1, 'embrace', 3, 'How do you embrace remote work?', 'long_text', 0, '["async-first"]', 'user')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source)
		 VALUES (1, 'why', 4, 'Why do you want to work here?', 'long_text', 0, '["passion"]', 'user')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source)
		 VALUES (1, 'veteran_status', 5, 'VeteranStatus', 'choice', 0, '["Not a veteran"]', 'user')`,

		`INSERT INTO answer_version (form, key, position, answer, source, created_at)
		 VALUES (1, 'racial', 1, '["Asian"]', 'user', '` + now + `')`,
		`INSERT INTO answer_version (form, key, position, answer, source, created_at)
		 VALUES (1, 'embrace', 1, '["async-first"]', 'user', '` + now + `')`,

		`INSERT INTO qa (question, answer, created_at, updated_at, account)
		 VALUES ('Have you ever been convicted of a felony?', 'No', '` + now + `', '` + now + `', 1)`,
		`INSERT INTO qa (question, answer, created_at, updated_at, account)
		 VALUES ('What is your racial identity?', 'Asian', '` + now + `', '` + now + `', 1)`,
		`INSERT INTO qa (question, answer, created_at, updated_at, account)
		 VALUES ('Are you disabled?', 'No', '` + now + `', '` + now + `', 1)`,
		`INSERT INTO qa (question, answer, created_at, updated_at, account)
		 VALUES ('How do you embrace remote work?', 'async-first', '` + now + `', '` + now + `', 1)`,
		`INSERT INTO qa (question, answer, created_at, updated_at, account)
		 VALUES ('Why do you want to work here?', 'I like the product.', '` + now + `', '` + now + `', 1)`,

		`INSERT INTO me (account, data) VALUES (1, '{"name":"Test","demographics":{"gender":"woman"}}')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	d.Close()

	d, err := db.Open(path, db.Migrations)
	if err != nil {
		t.Fatalf("open after: %v", err)
	}
	defer d.Close()

	rows, err := d.Query(`SELECT question FROM qa ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var q string
		rows.Scan(&q)
		got = append(got, q)
	}
	want := []string{
		"How do you embrace remote work?",
		"Why do you want to work here?",
	}
	if !slices.Equal(got, want) {
		t.Errorf("qa after migration = %q, want %q", got, want)
	}

	frows, err := d.Query(`SELECT key, answer FROM application_field ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	defer frows.Close()
	type field struct{ key, answer string }
	var fields []field
	for frows.Next() {
		var f field
		frows.Scan(&f.key, &f.answer)
		fields = append(fields, f)
	}
	wantFields := []field{
		{"racial", "[]"},
		{"disabled", "[]"},
		{"convicted", "[]"},
		{"embrace", `["async-first"]`},
		{"why", `["passion"]`},
		{"veteran_status", "[]"},
	}
	if !slices.Equal(fields, wantFields) {
		t.Errorf("application_field after migration = %+v, want %+v", fields, wantFields)
	}

	vrows, err := d.Query(`SELECT key FROM answer_version ORDER BY key`)
	if err != nil {
		t.Fatal(err)
	}
	defer vrows.Close()
	var vkeys []string
	for vrows.Next() {
		var k string
		vrows.Scan(&k)
		vkeys = append(vkeys, k)
	}
	if wantKeys := []string{"embrace"}; !slices.Equal(vkeys, wantKeys) {
		t.Errorf("answer_version after migration keys = %q, want %q", vkeys, wantKeys)
	}

	var demo *string
	if err := d.QueryRow(`SELECT json_extract(data, '$.demographics') FROM me WHERE account = 1`).Scan(&demo); err != nil {
		t.Fatal(err)
	}
	if demo != nil {
		t.Errorf("me.data still contains demographics after migration: %q", *demo)
	}
}
