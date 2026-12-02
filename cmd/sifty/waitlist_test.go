package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
)

func TestAnAddressJoinsTheWaitlistOnceWithoutASessionAndOnlyAnAdministratorSeesIt(t *testing.T) {
	clock := clockedServe(t)
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true, "--site", testSite)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	database, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	body := func(address, email string, solved bool) map[string]any {
		resp := siteSend(t, "GET", port, "/api/access/challenge", testSite, map[string]string{"X-Real-IP": address}, nil, nil)
		var issued struct{ Challenge string }
		json.NewDecoder(resp.Body).Decode(&issued)
		clock.Advance(4 * time.Second)
		nonce := 0
		for sum := sha256.Sum256([]byte(issued.Challenge + ":0")); (sum[0] == 0) != solved; sum = sha256.Sum256([]byte(issued.Challenge + ":" + strconv.Itoa(nonce))) {
			nonce++
		}
		return map[string]any{"email": email, "website": "", "challenge": issued.Challenge, "nonce": strconv.Itoa(nonce)}
	}
	join := func(address string, in map[string]any) (int, string) {
		resp := siteSend(t, "POST", port, "/api/waitlist", testSite, map[string]string{"X-Real-IP": address}, in, nil)
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		text, _ := out["error"].(string)
		return resp.StatusCode, text
	}
	listed := func() (n int) {
		database.QueryRow(`SELECT count(*) FROM waitlist`).Scan(&n)
		return
	}
	answered := func(name string, status int, text string, wantStatus int, wantText string, wantRows int) {
		t.Helper()
		if status != wantStatus || text != wantText || listed() != wantRows {
			t.Errorf("%s = %d %q with %d rows, want %d %q with %d", name, status, text, listed(), wantStatus, wantText, wantRows)
		}
	}
	const own, refresh = "203.0.113.7", "Refresh the page and try again."

	status, text := join(own, body(own, "Ada@Example.com", true))
	answered("a solved join", status, text, 204, "", 1)
	status, text = join(own, body(own, "ada@example.com", true))
	answered("the same address in other letter case", status, text, 204, "", 1)
	status, text = join(own, body(own, "ada@example.com", false))
	answered("a listed address with an unsolved challenge", status, text, 422, refresh, 1)
	again := body(own, "ada@example.com", true)
	join(own, again)
	status, text = join(own, again)
	answered("a listed address with a reused challenge", status, text, 422, refresh, 1)

	at := clock.Now().UTC().Format(time.RFC3339)
	for i := range 3 {
		database.Exec(`INSERT INTO waitlist (email, joined_at, address, network) VALUES (?, ?, '203.0.113.50', '203.0.113.0/24')`, fmt.Sprintf("seed%d@example.com", i), at)
	}
	status, text = join("203.0.113.50", body("203.0.113.50", "ada@example.com", true))
	answered("a listed address sent from an address with 3 joins", status, text, 429, "Too many requests from your network. Try again tomorrow.", 4)

	database.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?) INSERT INTO waitlist (email, joined_at, address, network) SELECT 'bulk' || i || '@example.com', ?, '', '' FROM n`, 1000-listed(), at)
	status, text = join(own, body(own, "ada@example.com", true))
	answered("a listed address at 1,000 rows", status, text, 423, "The list is full for now.", 1000)

	var shown struct {
		Waitlist []struct {
			ID              int64
			Email, JoinedAt string
		}
	}
	list, _ := callAs(t, base, cookieOf(base), "GET", "/api/admin/waitlist", nil)
	json.Unmarshal([]byte(list), &shown)
	var id int64
	for _, e := range shown.Waitlist {
		if e.Email == "Ada@Example.com" && e.JoinedAt != "" {
			id = e.ID
		}
	}
	if id == 0 {
		t.Fatalf("the administrator's list has no dated row for the joined address among %d rows", len(shown.Waitlist))
	}
	if text, status := callAs(t, base, cookieOf(base), "DELETE", fmt.Sprintf("/api/admin/waitlist/%d", id), nil); status != 204 || listed() != 999 {
		t.Errorf("deleting the row = %d %s with %d rows left, want 204 and 999", status, text, listed())
	}
}
