package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

type mockSender struct {
	mu   sync.Mutex
	sent []string
}

func (m *mockSender) Send(_ context.Context, to, subject, text string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, text)
	return nil
}

func (m *mockSender) lastBody() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.sent) == 0 {
		return ""
	}
	return m.sent[len(m.sent)-1]
}

func extractConfirmToken(body string) string {
	const marker = "/?confirm="
	i := strings.Index(body, marker)
	if i < 0 {
		return ""
	}
	rest := body[i+len(marker):]
	if j := strings.IndexAny(rest, " \n\t"); j >= 0 {
		return rest[:j]
	}
	return rest
}

func newSignupServer(t *testing.T, sender *mockSender) (port int, d *db.DB) {
	t.Helper()
	d = openTestDB(t)
	flags := features.New(d, nil)
	open := true
	if err := flags.Set(context.Background(), features.SignUp, features.FlagChange{Global: &open}); err != nil {
		t.Fatalf("open sign-up: %v", err)
	}
	return newSignupServerOn(t, d, sender, flags), d
}

func newSignupServerOn(t *testing.T, d *db.DB, sender *mockSender, flags *features.Flags) (port int) {
	t.Helper()
	accounts := auth.New(d, serveClock)
	r := runner.New(d, nil, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port = l.Addr().(*net.TCPAddr).Port
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{
		Version: "test",
		Port:    port,
		Logger:  logger,
		Site:    testSite,
		Session: auth.HasSession(accounts),
	}, func(mux *http.ServeMux) {
		registerAllRoutes(mux, logger, nil, d, serveClock, nil, nil, nil, nil, t.TempDir(),
			candidate.Readers{},
			collect.New(nil, nil, nil, nil, nil, false, nil, logger),
			r, nil, t.TempDir(), nil, nil, nil, nil,
			accounts, testSite, sender, flags, withOwnModel, locate.Finder{Boards: boardLists{}})
	})
	ts := httptest.NewUnstartedServer(h)
	ts.Listener = l
	ts.Start()
	t.Cleanup(ts.Close)
	signInHarness(t, fmt.Sprintf("127.0.0.1:%d", port), accounts)
	return port
}

func TestSigningUpMakesAnAccountOnlyWhenTheMailedLinkIsConfirmedOnceInTime(t *testing.T) {
	clock := newTestClock()
	wasClock, wasBits := serveClock, auth.ChallengeBits
	serveClock, auth.ChallengeBits = clock.Now, 8
	t.Cleanup(func() { serveClock, auth.ChallengeBits = wasClock, wasBits })

	sender := &mockSender{}
	port, d := newSignupServer(t, sender)

	const confirmPassword = "long-confirm-pass-24"

	solveFor := func(challenge string, want bool) string {
		for n := 0; ; n++ {
			sum := sha256.Sum256([]byte(challenge + ":" + strconv.Itoa(n)))
			if (sum[0] == 0) == want {
				return strconv.Itoa(n)
			}
		}
	}
	getChallenge := func(address string) string {
		resp := siteSend(t, "GET", port, "/api/access/challenge", testSite, map[string]string{"X-Real-IP": address}, nil, nil)
		var out struct{ Challenge string }
		json.NewDecoder(resp.Body).Decode(&out)
		clock.Advance(4 * time.Second)
		return out.Challenge
	}
	request := func(address, email string, extra map[string]any) (int, map[string]any) {
		c := getChallenge(address)
		body := map[string]any{"email": email, "website": "", "challenge": c, "nonce": solveFor(c, true)}
		for k, v := range extra {
			body[k] = v
		}
		if body["nonce"] == "unsolved" {
			body["nonce"] = solveFor(c, false)
		}
		resp := siteSend(t, "POST", port, "/api/access-requests", testSite, map[string]string{"X-Real-IP": address}, body, nil)
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	confirm := func(token, password string) *http.Response {
		return siteSend(t, "POST", port, "/api/access-requests/confirm", testSite, nil, map[string]any{"token": token, "password": password}, nil)
	}

	if status, _ := request("203.0.113.1", "alice@example.com", map[string]any{"role": "administrator", "password": "injected-pass-1"}); status != 204 {
		t.Fatalf("sign up = %d, want 204", status)
	}
	aliceMailBody := sender.lastBody()
	if aliceMailBody == "" {
		t.Fatal("no mail was sent")
	}
	aliceToken := extractConfirmToken(aliceMailBody)
	if aliceToken == "" {
		t.Fatalf("no confirm token found in mail body: %q", aliceMailBody)
	}

	var cnt int
	d.QueryRow(`SELECT count(*) FROM account WHERE email = 'alice@example.com'`).Scan(&cnt)
	if cnt != 0 {
		t.Error("account should not exist before confirmation")
	}
	injected := map[string]any{"login": "alice@example.com", "password": "injected-pass-1"}
	if r := siteSend(t, "POST", port, "/api/session", testSite, nil, injected, nil); r.StatusCode == 200 {
		t.Error("sign in with the sign-up body's password before confirmation succeeded")
	}

	if status, _ := request("203.0.113.7", "shortpass@example.com", nil); status != 204 {
		t.Fatalf("sign up for short-password test = %d, want 204", status)
	}
	shortToken := extractConfirmToken(sender.lastBody())

	if status, _ := request("203.0.113.5", "expired@example.com", nil); status != 204 {
		t.Fatalf("sign up for expiry test = %d, want 204", status)
	}
	expiredToken := extractConfirmToken(sender.lastBody())

	clock.Advance(23 * time.Hour)

	resp := confirm(aliceToken, confirmPassword)
	var aliceOut map[string]any
	json.NewDecoder(resp.Body).Decode(&aliceOut)
	if resp.StatusCode != 200 || len(resp.Cookies()) == 0 || aliceOut["login"] != "alice@example.com" {
		t.Fatalf("first confirm at 23h = %d %v, want 200 with session", resp.StatusCode, aliceOut)
	}
	var state string
	d.QueryRow(`SELECT state FROM account WHERE email = 'alice@example.com'`).Scan(&state)
	if state != "active" {
		t.Errorf("after confirm: account state = %q, want active", state)
	}

	if r := siteSend(t, "POST", port, "/api/session", testSite, nil,
		map[string]any{"login": "alice@example.com", "password": confirmPassword}, nil); r.StatusCode != 200 {
		body, _ := io.ReadAll(r.Body)
		t.Errorf("sign in with password chosen at confirmation = %d %s, want 200", r.StatusCode, body)
	}
	if r := siteSend(t, "POST", port, "/api/session", testSite, nil, injected, nil); r.StatusCode == 200 {
		t.Error("sign in with the sign-up body's password after confirmation succeeded")
	}

	var aliceRole string
	d.QueryRow(`SELECT role FROM account WHERE email = 'alice@example.com'`).Scan(&aliceRole)
	if aliceRole != "member" {
		t.Errorf("alice role = %q, want member (extra fields in sign-up body must be ignored)", aliceRole)
	}

	if r := confirm(shortToken, "11_chars_xx"); r.StatusCode != 422 {
		body, _ := io.ReadAll(r.Body)
		t.Errorf("confirm with 11-char password = %d %s, want 422", r.StatusCode, body)
	}
	var shortCnt int
	d.QueryRow(`SELECT count(*) FROM account WHERE email = 'shortpass@example.com'`).Scan(&shortCnt)
	if shortCnt != 0 {
		t.Error("short-password confirm: account must not be created")
	}
	if r := confirm(shortToken, confirmPassword); r.StatusCode != 200 {
		body, _ := io.ReadAll(r.Body)
		t.Errorf("confirm shortpass with valid password after rejected 11-char attempt = %d %s, want 200", r.StatusCode, body)
	}

	clock.Advance(2 * time.Hour)

	if r := confirm(expiredToken, confirmPassword); r.StatusCode != 410 {
		body, _ := io.ReadAll(r.Body)
		t.Errorf("confirm of an expired link = %d %s, want 410", r.StatusCode, body)
	}
	var expiredCnt int
	d.QueryRow(`SELECT count(*) FROM account WHERE email = 'expired@example.com'`).Scan(&expiredCnt)
	if expiredCnt != 0 {
		t.Error("expired confirm: account must not be created")
	}

	if resp := confirm(aliceToken, confirmPassword); resp.StatusCode != 410 {
		body, _ := io.ReadAll(resp.Body)
		t.Errorf("second confirm of same token = %d %s, want 410", resp.StatusCode, body)
	}

	if status, _ := request("192.0.2.8", "clash@example.com", nil); status != 204 {
		t.Fatalf("sign up for the clash = %d, want 204", status)
	}
	clashToken := extractConfirmToken(sender.lastBody())
	d.Exec(`UPDATE account SET email = 'CLASH@example.com' WHERE login = 'shortpass@example.com'`)
	if r := confirm(clashToken, confirmPassword); r.StatusCode != 409 {
		t.Errorf("confirm of an e-mail taken since the sign-up = %d, want 409", r.StatusCode)
	}
	var clashCnt int
	d.QueryRow(`SELECT count(*) FROM account WHERE login = 'clash@example.com'`).Scan(&clashCnt)
	if clashCnt != 0 {
		t.Error("confirm of a taken e-mail made an account")
	}

	sentBefore := len(sender.sent)
	if status, _ := request("203.0.113.100", "honeypot@example.com", map[string]any{"website": "x"}); status != 204 {
		t.Errorf("honeypot: status = %d, want 204", status)
	}
	if len(sender.sent) != sentBefore {
		t.Errorf("honeypot: mail was sent, want none")
	}
	var hcnt int
	d.QueryRow(`SELECT count(*) FROM signup WHERE email = 'honeypot@example.com'`).Scan(&hcnt)
	if hcnt != 0 {
		t.Error("honeypot: signup row created, want none")
	}

	{
		resp := siteSend(t, "GET", port, "/api/access/challenge", testSite, map[string]string{"X-Real-IP": "203.0.113.101"}, nil, nil)
		var cOut struct{ Challenge string }
		json.NewDecoder(resp.Body).Decode(&cOut)
		nonce := solveFor(cOut.Challenge, true)
		r := siteSend(t, "POST", port, "/api/access-requests", testSite, map[string]string{"X-Real-IP": "203.0.113.101"},
			map[string]any{"email": "toofast@example.com", "website": "", "challenge": cOut.Challenge, "nonce": nonce}, nil)
		if r.StatusCode != 204 {
			t.Errorf("too-fast: status = %d, want 204", r.StatusCode)
		}
		if len(sender.sent) != sentBefore {
			t.Errorf("too-fast: mail was sent, want none")
		}
		var fcnt int
		d.QueryRow(`SELECT count(*) FROM signup WHERE email = 'toofast@example.com'`).Scan(&fcnt)
		if fcnt != 0 {
			t.Error("too-fast: signup row created, want none")
		}
	}

	used := getChallenge("203.0.113.2")
	nonce := solveFor(used, true)
	firstBody := map[string]any{"email": "first@example.com", "website": "", "challenge": used, "nonce": nonce}
	siteSend(t, "POST", port, "/api/access-requests", testSite, map[string]string{"X-Real-IP": "203.0.113.2"}, firstBody, nil)
	firstBody["email"] = "second@example.com"
	if resp := siteSend(t, "POST", port, "/api/access-requests", testSite, map[string]string{"X-Real-IP": "203.0.113.2"}, firstBody, nil); resp.StatusCode != 422 {
		body, _ := io.ReadAll(resp.Body)
		t.Errorf("the same challenge reused = %d %s, want 422 to refresh", resp.StatusCode, body)
	}

	if status, _ := request("203.0.113.3", "x", map[string]any{"nonce": "unsolved"}); status != 422 {
		t.Errorf("a nonce that does not solve the challenge = %d, want 422", status)
	}

	if status, body := request("203.0.113.4", "alice@example.com", nil); status != 409 || body["error"] != "An account with this e-mail exists. Sign in instead." {
		t.Errorf("a taken e-mail = %d %v, want 409", status, body)
	}

	seed := func(address, network string, n int) {
		at := clock.Now().UTC().Format(time.RFC3339)
		for i := range n {
			d.Exec(`INSERT INTO signup (email, token_hash, created_at, address, network) VALUES (?, ?, ?, ?, ?)`,
				fmt.Sprintf("seed-%s-%d@example.com", address, i),
				fmt.Sprintf("h-%s-%d", address, i),
				at, address, network)
		}
	}
	for i := range 3 {
		d.Exec(`INSERT INTO signup (email, token_hash, created_at, address, network) VALUES (?, ?, ?, ?, ?)`,
			"emailcap@example.com",
			fmt.Sprintf("ecap-h-%d", i),
			clock.Now().UTC().Format(time.RFC3339),
			fmt.Sprintf("10.%d.0.1", i+1),
			fmt.Sprintf("10.%d.0.0/24", i+1))
	}
	if status, body := request("10.4.0.1", "emailcap@example.com", nil); status != 429 || body["error"] != "We already sent a link to this address. Check your mail, or try again tomorrow." {
		t.Errorf("4th sign-up for one e-mail from a 4th network = %d %v, want 429 with the e-mail cap message", status, body)
	}

	seed("203.0.113.50", "203.0.113.0/24", 3)
	if status, body := request("203.0.113.50", "fourth@example.com", nil); status != 429 || body["error"] != "Too many requests from your network. Try again tomorrow." {
		t.Errorf("a 4th request from one address = %d %v, want 429", status, body)
	}
	for i := range 10 {
		seed(fmt.Sprintf("198.51.100.%d", i+1), "198.51.100.0/24", 1)
	}
	if status, _ := request("198.51.100.200", "eleventh@example.com", nil); status != 429 {
		t.Errorf("an 11th request from one /24 = %d, want 429", status)
	}

	var existing int
	d.QueryRow(`SELECT count(*) FROM signup WHERE created_at > ?`, clock.Now().Add(-25*time.Hour).UTC().Format(time.RFC3339)).Scan(&existing)
	d.Exec(`INSERT INTO signup (email, token_hash, created_at, address, network) VALUES (?, ?, ?, '2001:db8:1::1', '2001:db8:1::/64')`,
		fmt.Sprintf("fill@example.com"),
		"fill-hash",
		clock.Now().UTC().Format(time.RFC3339))
	for i := existing + 1; i < 50; i++ {
		d.Exec(`INSERT INTO signup (email, token_hash, created_at, address, network) VALUES (?, ?, ?, '2001:db8:2::1', '2001:db8:2::/64')`,
			fmt.Sprintf("cap%d@example.com", i),
			fmt.Sprintf("cap-h-%d", i),
			clock.Now().UTC().Format(time.RFC3339))
	}
	if status, body := request("2001:db8:3::5", "overflow@example.com", nil); status != 503 || body["error"] != "Sign-up is closed for now. Try again later." {
		t.Errorf("a request with 50 pending = %d %v, want 503", status, body)
	}

}

func TestSignInFindsTheAccountByItsLoginOrByItsOneEmail(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true, "--site", testSite)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	store := auth.New(d, time.Now)
	ctx := context.Background()

	id, err := store.Add(ctx, "bylogin", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE account SET email = 'bylogin@example.com' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}

	if _, status, text := signInAs(t, base, "bylogin", testPassword); status != 200 {
		t.Errorf("sign in by login = %d %q, want 200", status, text)
	}
	if _, status, text := signInAs(t, base, "bylogin@example.com", testPassword); status != 200 {
		t.Errorf("sign in by e-mail = %d %q, want 200", status, text)
	}
	if _, status, text := signInAs(t, base, "BYLOGIN@EXAMPLE.COM", testPassword); status != 200 {
		t.Errorf("sign in by uppercase e-mail = %d %q, want 200", status, text)
	}

	id1, err := store.Add(ctx, "shared1", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	id2, err := store.Add(ctx, "shared2", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE account SET email = 'shared@example.com' WHERE id IN (?, ?)`, id1, id2); err != nil {
		t.Fatal(err)
	}
	if _, status, _ := signInAs(t, base, "shared@example.com", testPassword); status != 401 {
		t.Errorf("sign in by e-mail shared by two password accounts = %d, want 401", status)
	}

	idOAuth, err := store.Add(ctx, "oauthonly", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE account SET email = 'mixed@example.com', password = '!' WHERE id = ?`, idOAuth); err != nil {
		t.Fatal(err)
	}
	idPass, err := store.Add(ctx, "mixedpass", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE account SET email = 'mixed@example.com' WHERE id = ?`, idPass); err != nil {
		t.Fatal(err)
	}
	if _, status, text := signInAs(t, base, "mixed@example.com", testPassword); status != 200 {
		t.Errorf("sign in by e-mail shared by OAuth and password account = %d %q, want 200", status, text)
	}

	idLock, err := store.Add(ctx, "lockfive", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Exec(`UPDATE account SET email = 'lock5@example.com' WHERE id = ?`, idLock); err != nil {
		t.Fatal(err)
	}
	lockNames := []string{"lock5@example.com", "LOCK5@EXAMPLE.COM", "Lock5@Example.Com", "lockfive", "LOCKFIVE"}
	for i, name := range lockNames {
		r := siteSend(t, "POST", port, "/api/session", testSite,
			map[string]string{"X-Real-IP": fmt.Sprintf("198.51.100.%d", i+1), "Origin": "https://" + testSite},
			signInReq{Login: name, Password: "wrong"}, nil)
		if r.StatusCode == 429 {
			t.Fatalf("wrong attempt %d (name %q) triggered lockout early", i+1, name)
		}
	}
	if r := siteSend(t, "POST", port, "/api/session", testSite,
		map[string]string{"X-Real-IP": "198.51.100.6", "Origin": "https://" + testSite},
		signInReq{Login: "lockfive", Password: testPassword}, nil); r.StatusCode != 429 {
		body, _ := io.ReadAll(r.Body)
		t.Errorf("sixth sign-in by login after five wrong e-mail and login attempts = %d %s, want 429", r.StatusCode, body)
	}
}
