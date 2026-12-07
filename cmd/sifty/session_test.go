package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/runner"
)

const testPassword = "correct horse battery"

func sessionServer(t *testing.T, clock *testClock) string {
	t.Helper()
	d := openTestDB(t)
	store := auth.New(d, clock.Now)
	if _, err := store.Add(context.Background(), "ada", testPassword); err != nil {
		t.Fatalf("add account: %v", err)
	}
	r := runner.New(d, map[string]int{"net": 1, "cpu": 1}, time.Now, nil)
	return newRouteServerWithAccounts(t, d, r, candidate.Readers{}, nil, nil, store, nil)
}

func signIn(t *testing.T, base, login, password string) (map[string]any, int) {
	t.Helper()
	return apiSend(t, "POST", base, "/api/session", map[string]string{"login": login, "password": password})
}

func TestWrongPasswordAndUnknownLoginGetTheSameAnswer(t *testing.T) {
	base := sessionServer(t, newTestClock())
	wrong, wrongStatus := signIn(t, base, "ada", "not the password")
	unknown, unknownStatus := signIn(t, base, "grace", testPassword)
	if wrongStatus != 401 || unknownStatus != 401 {
		t.Fatalf("statuses = %d and %d, want 401 and 401", wrongStatus, unknownStatus)
	}
	if wrong["error"] != "Wrong login or password" || unknown["error"] != wrong["error"] {
		t.Errorf("wrong password: %v; unknown login: %v; want the same text", wrong, unknown)
	}
}

func TestFailedSignInsWaitLongerPerLoginAndPerAddress(t *testing.T) {
	clock := newTestClock()
	base := sessionServer(t, clock)
	for range 5 {
		signIn(t, base, "ada", "not the password")
	}
	body, status := signIn(t, base, "ada", testPassword)
	if status != 429 || body["retryAfter"] != 1.0 || !strings.Contains(body["error"].(string), "1 second") {
		t.Fatalf("right password before the wait = %d %v, want 429 with retryAfter 1 and the wait named", status, body)
	}
	clock.Advance(time.Second)
	if _, status := signIn(t, base, "ada", testPassword); status != 200 {
		t.Fatalf("right password after the wait = %d, want 200", status)
	}

	for _, login := range []string{"one", "two", "three", "four", "five"} {
		signIn(t, base, login, "not the password")
	}
	if body, status := signIn(t, base, "ada", testPassword); status != 429 {
		t.Errorf("sixth try after five failures over five logins = %d %v, want 429", status, body)
	}
}

func runAccount(t *testing.T, dir, stdin string, args ...string) error {
	t.Helper()
	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	pw.WriteString(stdin)
	pw.Close()
	saved := os.Stdin
	os.Stdin = pr
	defer func() { os.Stdin = saved; pr.Close() }()
	return run(context.Background(), []string{"account", args[0], "--data-dir", dir, args[1]}, io.Discard, io.Discard)
}

func sessionCall(t *testing.T, method, base string, payload any, cookie *http.Cookie) (map[string]any, *http.Response) {
	t.Helper()
	body, _ := json.Marshal(payload)
	req, _ := http.NewRequest(method, base+"/api/session", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s /api/session: %v", method, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return out, resp
}

func signedInServer(t *testing.T) (base, dir string, cookie *http.Cookie) {
	t.Helper()
	dir = t.TempDir()
	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "ada"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	port, cancel := startServerBare(t, dir, true, io.Discard)
	t.Cleanup(cancel)
	base = fmt.Sprintf("http://127.0.0.1:%d", port)
	body, resp := sessionCall(t, "POST", base, signInReq{Login: "ada", Password: testPassword}, nil)
	if resp.StatusCode != 200 || body["login"] != "ada" {
		t.Fatalf("sign in = %d %v, want 200 with the login", resp.StatusCode, body)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "sifty_session" {
			cookie = c
		}
	}
	if cookie == nil {
		t.Fatal("sign in set no sifty_session cookie")
	}
	return base, dir, cookie
}

func TestSignInGivesAStrictHttpOnlySessionAndSignOutEndsIt(t *testing.T) {
	base, dir, cookie := signedInServer(t)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/" || cookie.Secure || cookie.Domain != "" {
		t.Errorf("cookie = %+v, want HttpOnly, SameSite=Strict, Path=/, not Secure, no Domain", cookie)
	}
	database, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var stored []byte
	if err := database.QueryRow(`SELECT token_hash FROM session`).Scan(&stored); err != nil {
		t.Fatalf("read the session row: %v", err)
	}
	sum := sha256.Sum256([]byte(cookie.Value))
	if !bytes.Equal(stored, sum[:]) {
		t.Errorf("the session row holds %x, want the SHA-256 of the cookie's value", stored)
	}
	if body, resp := sessionCall(t, "GET", base, nil, cookie); resp.StatusCode != 200 || body["login"] != "ada" {
		t.Errorf("GET with the session = %d %v, want 200 with the login", resp.StatusCode, body)
	}
	if _, resp := sessionCall(t, "DELETE", base, nil, cookie); resp.StatusCode != 204 {
		t.Fatalf("DELETE = %d, want 204", resp.StatusCode)
	}
	if body, resp := sessionCall(t, "GET", base, nil, cookie); resp.StatusCode != 401 || body["error"] == nil {
		t.Errorf("GET after sign-out = %d %v, want 401 with an error", resp.StatusCode, body)
	}
}

func TestAccountCommandStoresASlowHashAndAPasswordChangeEndsSessions(t *testing.T) {
	base, dir, cookie := signedInServer(t)
	database, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	var stored string
	if err := database.QueryRow(`SELECT password FROM account WHERE login = 'ada'`).Scan(&stored); err != nil {
		t.Fatalf("read the account row: %v", err)
	}
	parts := strings.Split(stored, "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" || parts[1] != "600000" || strings.Contains(stored, testPassword) {
		t.Fatalf("stored password = %q, want pbkdf2-sha256 with 600000 iterations and not the password", stored)
	}

	if err := runAccount(t, dir, "another long password\nanother long password\n", "password", "ada"); err != nil {
		t.Fatalf("account password: %v", err)
	}
	if body, resp := sessionCall(t, "GET", base, nil, cookie); resp.StatusCode != 401 {
		t.Errorf("GET with a session from before the password change = %d %v, want 401", resp.StatusCode, body)
	}
}
