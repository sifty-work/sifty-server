package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/db"
)

func scalar(t *testing.T, d *db.DB, query string) string {
	t.Helper()
	var v sql.NullString
	if err := d.QueryRow(query).Scan(&v); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return v.String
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
