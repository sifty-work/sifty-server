package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
)

func TestAnAccessRequestMakesAPendingAccountThatCannotSignIn(t *testing.T) {
	clock := newTestClock()
	wasClock, wasBits := serveClock, auth.ChallengeBits
	serveClock, auth.ChallengeBits = clock.Now, 8
	t.Cleanup(func() { serveClock, auth.ChallengeBits = wasClock, wasBits })
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true, "--site", testSite)
	defer cancel()
	database, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()

	send := func(method, path, address string, body any) (int, map[string]any, int) {
		resp := siteSend(t, method, port, path, testSite, map[string]string{"X-Real-IP": address}, body, nil)
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out, len(resp.Cookies())
	}
	solve := func(challenge string, wantSolved bool) string {
		for n := 0; ; n++ {
			sum := sha256.Sum256([]byte(challenge + ":" + strconv.Itoa(n)))
			if (sum[0] == 0) == wantSolved {
				return strconv.Itoa(n)
			}
		}
	}
	challenge := func(address string) string {
		_, body, _ := send("GET", "/api/access/challenge", address, nil)
		if body["bits"] != 8.0 {
			t.Fatalf("the challenge asks for %v bits, want 8", body["bits"])
		}
		clock.Advance(4 * time.Second)
		return body["challenge"].(string)
	}
	request := func(address, login string, extra map[string]any) (int, map[string]any) {
		c := challenge(address)
		body := map[string]any{"login": login, "password": "a long enough password", "email": login + "@example.com", "website": "", "challenge": c, "nonce": solve(c, true)}
		for k, v := range extra {
			body[k] = v
		}
		if body["nonce"] == "unsolved" {
			body["nonce"] = solve(c, false)
		}
		status, out, _ := send("POST", "/api/access-requests", address, body)
		return status, out
	}
	row := func(login string) (role, state, address, network string) {
		database.QueryRow(`SELECT role, state, address, network FROM account WHERE login=?`, login).Scan(&role, &state, &address, &network)
		return
	}

	if status, _ := request("203.0.113.7", "newbie", nil); status != 204 {
		t.Fatalf("a solved request = %d, want 204", status)
	}
	if role, state, address, network := row("newbie"); role != "member" || state != "pending" || address != "203.0.113.7" || network != "203.0.113.0/24" {
		t.Errorf("the account = %s %s %s %s, want a pending member from 203.0.113.7 in 203.0.113.0/24", role, state, address, network)
	}
	if status, _ := request("203.0.113.7", "sneaky", map[string]any{"role": "administrator", "state": "active"}); status != 204 {
		t.Fatalf("a request that also names a role = %d, want 204", status)
	}
	if role, state, _, _ := row("sneaky"); role != "member" || state != "pending" {
		t.Errorf("a request that names a role made %s %s, want a pending member", role, state)
	}

	signIn := func(login, password string) (int, string, int) {
		status, body, cookies := send("POST", "/api/session", "203.0.113.7", signInReq{Login: login, Password: password})
		text, _ := body["error"].(string)
		return status, text, cookies
	}
	if status, text, cookies := signIn("newbie", "a long enough password"); status != 401 || text != "Your request is waiting for approval." || cookies != 0 {
		t.Errorf("a pending account signing in = %d %q with %d cookies, want 401 waiting for approval and none", status, text, cookies)
	}
	if status, text, _ := signIn("newbie", "not the password"); status != 401 || text != "Wrong login or password" {
		t.Errorf("a pending account with a wrong password = %d %q, want a wrong login", status, text)
	}

	used := challenge("203.0.113.8")
	first := map[string]any{"login": "firstuse", "password": "a long enough password", "email": "first@example.com", "website": "", "challenge": used, "nonce": solve(used, true)}
	if status, _, _ := send("POST", "/api/access-requests", "203.0.113.8", first); status != 204 {
		t.Fatalf("a request with a fresh challenge = %d, want 204", status)
	}
	first["login"] = "seconduse"
	if status, body, _ := send("POST", "/api/access-requests", "203.0.113.8", first); status != 422 || body["error"] != "Refresh the page and try again." {
		t.Errorf("the same challenge again = %d %v, want 422 to refresh", status, body)
	}
	if status, _ := request("203.0.113.9", "unsolved", map[string]any{"nonce": "unsolved"}); status != 422 {
		t.Errorf("a nonce that does not solve its challenge = %d, want 422", status)
	}
	if status, body := request("203.0.113.9", "harness", nil); status != 409 || body["error"] != "This login is taken." {
		t.Errorf("a taken login = %d %v, want 409", status, body)
	}
	if status, text, cookies := signIn("harness", harnessPassword); status != 200 || cookies == 0 {
		t.Errorf("the owner signing in after the clash = %d %q, want 200 with a cookie", status, text)
	}

	seed := func(state, address, network string, n int) {
		at := clock.Now().UTC().Format(time.RFC3339)
		for i := range n {
			database.Exec(`INSERT INTO account (login, password, created_at, state, requested_at, address, network) VALUES (?, 'x', ?, ?, ?, ?, ?)`, fmt.Sprintf("seed-%s-%s-%d", state, address, i), at, state, at, address, network)
		}
	}
	seed("disabled", "203.0.113.50", "203.0.113.0/24", 3)
	if status, body := request("203.0.113.50", "fourth", nil); status != 429 || body["error"] != "Too many requests from your network. Try again tomorrow." {
		t.Errorf("a 4th request from one address = %d %v, want 429", status, body)
	}
	for i := range 10 {
		seed("disabled", fmt.Sprintf("198.51.100.%d", i+1), "198.51.100.0/24", 1)
	}
	if status, _ := request("198.51.100.200", "eleventh", nil); status != 429 {
		t.Errorf("an 11th request from one /24 = %d, want 429", status)
	}

	var pending int
	database.QueryRow(`SELECT count(*) FROM account WHERE state='pending'`).Scan(&pending)
	seed("pending", "2001:db8:1::", "2001:db8:1::/64", 20-pending)
	if status, body := request("2001:db8:2::5", "closed", nil); status != 423 || body["error"] != "Requests are closed for now. Try again later." {
		t.Errorf("a request with 20 waiting = %d %v, want 423", status, body)
	}
}
