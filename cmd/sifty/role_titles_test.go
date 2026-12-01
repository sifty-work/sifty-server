package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestAMemberGetsRoleTitlesWithNothingPersonal(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "grace"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	_, signedIn := sessionCall(t, "POST", base, signInReq{Login: "grace", Password: testPassword}, nil)
	grace := signedIn.Cookies()[0]
	d, _ := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	defer d.Close()
	first := insertFullVacancy(t, d, "https://example.com/jobs/1", "Senior Zephyr Engineer - Remote (EU)", "Acme")
	insertFullVacancy(t, d, "https://example.com/jobs/2", "Zephyr Engineer", "Acme")
	insertFullVacancy(t, d, "https://example.com/jobs/3", "zephyr engineer", "Bolt")
	gone := insertFullVacancy(t, d, "https://example.com/jobs/4", "Zephyr Engineer", "Cobalt")
	for _, q := range []string{
		`UPDATE vacancy SET expires_at='2000-01-01T00:00:00Z' WHERE id=` + fmt.Sprint(gone),
		`UPDATE profile SET data='{"name":"Quokka Plan","targetRoles":["Zephyr Wrangler"]}' WHERE account=1`,
		`UPDATE account SET login='quokka-login', email='quokka@mail.example.test' WHERE id=1`,
		`INSERT INTO application_form (id, account, vacancy, url, system, state, read_at) VALUES (7, 1, ` + fmt.Sprint(first) + `, 'https://example.com/apply', 'page', 'read', 'then')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) VALUES (7, 'story', 0, 'Story', 'long_text', 1, '["Zephyr Quokka Harbour answer"]', 'drafted')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	for q, want := range map[string]string{
		"zeph":     `{"titles":[{"title":"Zephyr Engineer","count":2},{"title":"Senior Zephyr Engineer","count":1}]}`,
		" sen zep": `{"titles":[{"title":"Senior Zephyr Engineer","count":1}]}`,
		"quo":      `{"titles":[]}`,
	} {
		text, status := callAs(t, base, grace, "GET", "/api/role-titles?q="+strings.ReplaceAll(q, " ", "%20"), nil)
		if status != 200 || strings.TrimSpace(text) != want {
			t.Errorf("role titles for %q = %d %s, want %s", q, status, text, want)
		}
		for _, secret := range []string{"Wrangler", "Quokka", "quokka"} {
			if strings.Contains(text, secret) {
				t.Errorf("role titles for %q leak %q: %s", q, secret, text)
			}
		}
	}
}
