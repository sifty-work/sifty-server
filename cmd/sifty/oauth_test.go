package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
)

type fakeProvider struct{ *httptest.Server }

func newFakeProvider(t *testing.T, who map[string]map[string]any) *fakeProvider {
	t.Helper()
	f := &fakeProvider{}
	reply := func(w http.ResponseWriter, v any) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(v)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("POST /token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		reply(w, map[string]any{"access_token": "tok:" + r.PostForm.Get("code"), "token_type": "Bearer"})
	})
	mux.HandleFunc("GET /userinfo", func(w http.ResponseWriter, r *http.Request) {
		reply(w, who[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer tok:")])
	})
	mux.HandleFunc("GET /ghuser", func(w http.ResponseWriter, r *http.Request) {
		reply(w, map[string]any{"id": 4242, "email": "public@example.com"})
	})
	mux.HandleFunc("GET /ghemails", func(w http.ResponseWriter, r *http.Request) {
		reply(w, []map[string]any{{"email": "other@example.com", "primary": false, "verified": true}, {"email": "Octo.Cat@example.com", "primary": true, "verified": true}})
	})
	f.Server = httptest.NewServer(mux)
	t.Cleanup(f.Close)
	was := auth.ProviderAddresses
	t.Cleanup(func() { auth.ProviderAddresses = was })
	auth.ProviderAddresses = slices.Clone(was)
	for i := range auth.ProviderAddresses {
		p := &auth.ProviderAddresses[i]
		p.Auth, p.Token, p.User = f.URL+"/authorize", f.URL+"/token", f.URL+"/userinfo"
		if p.Emails != "" {
			p.User, p.Emails = f.URL+"/ghuser", f.URL+"/ghemails"
		}
	}
	return f
}

func providerServer(t *testing.T, who map[string]map[string]any) (fake *fakeProvider, dir string, port int, stop func()) {
	t.Helper()
	return providerServerWith(t, who, "features:\n  signup: true\n")
}

func providerServerWith(t *testing.T, who map[string]map[string]any, settings string) (fake *fakeProvider, dir string, port int, stop func()) {
	t.Helper()
	fake = newFakeProvider(t, who)
	dir = t.TempDir()
	credDir := t.TempDir()
	for name, val := range map[string]string{
		"sifty.GOOGLE_CLIENT_ID":     "google-id",
		"sifty.GOOGLE_CLIENT_SECRET": "google-secret",
		"sifty.GITHUB_CLIENT_ID":     "github-id",
		"sifty.GITHUB_CLIENT_SECRET": "github-secret",
	} {
		if err := os.WriteFile(filepath.Join(credDir, name), []byte(val+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CREDENTIALS_DIRECTORY", credDir)
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	port, stop = startServer(t, dir, true, "--site", testSite)
	return
}

var noFollow = &http.Client{Transport: rawTransport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func oauthGet(t *testing.T, port int, host, path string, cookies ...*http.Cookie) *http.Response {
	t.Helper()
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d%s", port, path), nil)
	req.Host = host
	for _, c := range cookies {
		if c != nil {
			req.AddCookie(c)
		}
	}
	resp, err := noFollow.Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	resp.Body.Close()
	return resp
}

func cookieNamed(resp *http.Response, name string) *http.Cookie {
	for _, c := range resp.Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func keptAfter(resp *http.Response, jar *http.Cookie) *http.Cookie {
	if c := cookieNamed(resp, "sifty_oauth"); c != nil && c.MaxAge < 0 {
		return nil
	}
	return jar
}

func TestProviderSignInMakesASessionOnlyForAStateThisBrowserStartedOnce(t *testing.T) {
	clock := clockedServe(t)
	person := func(sub, email string, verified bool) map[string]any {
		return map[string]any{"sub": sub, "email": email, "email_verified": verified}
	}
	_, dir, port, stop := providerServer(t, map[string]map[string]any{
		"active": person("sub-active", "ann@example.com", true), "pending": person("sub-pending", "pam@example.com", true), "disabled": person("sub-disabled", "dan@example.com", true),
		"fresh": person("sub-fresh", "Fresh.User@example.com", true), "unverified": person("sub-unverified", "un@example.com", false),
	})
	defer stop()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, state := range []string{"active", "pending", "disabled"} {
		d.Exec(`INSERT INTO account (login, password, created_at, role, state) VALUES (?, '!', 'then', 'member', ?)`, "login-"+state, state)
		d.Exec(`INSERT INTO account_identity (account, provider, subject, email, linked_at) VALUES ((SELECT id FROM account WHERE login = ?), 'google', ?, '', 'then')`, "login-"+state, "sub-"+state)
	}

	resp := siteSend(t, "GET", port, "/api/version", testSite, nil, nil, nil)
	var version struct {
		SignIn         []string
		SignInMessages map[string]string
	}
	json.NewDecoder(resp.Body).Decode(&version)
	if !slices.Equal(version.SignIn, []string{"google", "github"}) || version.SignInMessages["wrong"] == "" || version.SignInMessages["exists"] == "" {
		t.Errorf("the version answer = %+v, want both providers and the texts of the sign-in reasons", version)
	}

	start := func(provider, host string) (*url.URL, *http.Cookie) {
		resp := oauthGet(t, port, host, "/api/oauth/"+provider+"/start")
		loc, err := resp.Location()
		if resp.StatusCode != 302 || err != nil {
			t.Fatalf("starting %s = %d, want a redirect to the provider", provider, resp.StatusCode)
		}
		return loc, cookieNamed(resp, "sifty_oauth")
	}
	finish := func(provider string, loc *url.URL, code string, jar *http.Cookie) (string, *http.Response) {
		resp := oauthGet(t, port, testSite, "/api/oauth/"+provider+"/callback?code="+code+"&state="+url.QueryEscape(loc.Query().Get("state")), jar)
		return resp.Header.Get("Location"), resp
	}
	expect := func(what, got, want string, resp *http.Response) {
		t.Helper()
		if got != want || cookieNamed(resp, auth.SessionCookie) != nil {
			t.Errorf("%s = %s with session %v, want %s and no session", what, got, cookieNamed(resp, auth.SessionCookie) != nil, want)
		}
	}

	loc, jar := start("google", testSite)
	if jar == nil || jar.SameSite != http.SameSiteLaxMode || !jar.HttpOnly || !jar.Secure || jar.Path != "/api/oauth/" || jar.MaxAge != 600 {
		t.Errorf("the start cookie = %+v, want HttpOnly, Secure, Lax, Path /api/oauth/ and 10 minutes", jar)
	}
	if local, _ := start("google", fmt.Sprintf("127.0.0.1:%d", port)); local.Query().Get("redirect_uri") != "https://"+testSite+"/api/oauth/google/callback" {
		t.Errorf("the redirect address started on the local address = %s, want the site's callback", local.Query().Get("redirect_uri"))
	}
	if _, github := oauthGet(t, port, testSite, "/api/oauth/github/start").Location(); github != nil {
		t.Errorf("starting github: %v", github)
	}

	to, resp := finish("google", loc, "active", nil)
	expect("a callback without the cookie", to, "/?signin=state", resp)
	_, other := start("google", testSite)
	to, resp = finish("google", loc, "active", other)
	expect("a callback with another browser's cookie", to, "/?signin=state", resp)
	late, lateJar := start("google", testSite)
	clock.Advance(11 * time.Minute)
	to, resp = finish("google", late, "active", lateJar)
	expect("a callback after 10 minutes", to, "/?signin=state", resp)

	loc, jar = start("google", testSite)
	to, resp = finish("google", loc, "active", jar)
	session := cookieNamed(resp, auth.SessionCookie)
	if to != "/" || session == nil || !session.HttpOnly || session.SameSite != http.SameSiteStrictMode {
		t.Fatalf("a callback of a known active identity = %s with session %+v, want / and a Strict session", to, session)
	}
	if text, status := callAs(t, base, session, "GET", "/api/session", nil); status != 200 || !strings.Contains(text, `"login":"login-active"`) || !strings.Contains(text, `"identities":["google"]`) || !strings.Contains(text, `"hasPassword":false`) {
		t.Errorf("the session made through the provider = %d %s, want its account, its identity and no password", status, text)
	}
	to, resp = finish("google", loc, "active", keptAfter(resp, jar))
	expect("the same callback again", to, "/?signin=state", resp)

	for code, reason := range map[string]string{"pending": "wrong", "disabled": "wrong", "unverified": "email"} {
		loc, jar = start("google", testSite)
		to, resp = finish("google", loc, code, jar)
		expect("a callback of "+code, to, "/?signin="+reason, resp)
		if cleared := cookieNamed(resp, "sifty_oauth"); cleared == nil || cleared.MaxAge >= 0 {
			t.Errorf("the cookie after a callback of %s = %+v, want it cleared", code, cleared)
		}
	}
	loc, jar = start("google", testSite)
	to, resp = finish("google", loc, "fresh", jar)
	freshSession := cookieNamed(resp, auth.SessionCookie)
	if to != "/" || freshSession == nil || !freshSession.HttpOnly || freshSession.SameSite != http.SameSiteStrictMode {
		t.Fatalf("a callback of an unknown identity = %s with session %+v, want / and a Strict session", to, freshSession)
	}
	var state, email string
	d.QueryRow(`SELECT state, email FROM account WHERE login = 'fresh.user@example.com' AND password = '!' AND id IN (SELECT account FROM account_identity WHERE subject = 'sub-fresh')`).Scan(&state, &email)
	if state != "active" || email == "" {
		t.Errorf("the account made for an unknown identity = %q %q, want an active one with the e-mail", state, email)
	}
	loc, jar = start("github", testSite)
	to, resp = finish("github", loc, "any", jar)
	githubSession := cookieNamed(resp, auth.SessionCookie)
	if to != "/" || githubSession == nil {
		t.Errorf("a github callback of an unknown identity = %s with session %v, want / with a session", to, githubSession)
	}
	var subject string
	d.QueryRow(`SELECT subject FROM account_identity WHERE account = (SELECT id FROM account WHERE login = 'octo.cat@example.com')`).Scan(&subject)
	if subject != "4242" {
		t.Errorf("the github identity = %q, want its numeric id", subject)
	}

	for _, try := range [][2]string{{"login-active", "!"}, {"login-active", "any long enough password"}, {"Fresh.User", "!"}, {"Octo.Cat", "any long enough password"}} {
		if _, status, text := signInAs(t, base, try[0], try[1]); status != 401 || text != "Wrong login or password" {
			t.Errorf("signing in to %s with %q = %d %q, want 401 wrong login", try[0], try[1], status, text)
		}
	}
}

func TestLinkingAttachesTheIdentityOnlyToTheAccountTheStateWasStartedFor(t *testing.T) {
	_, dir, port, stop := providerServer(t, map[string]map[string]any{
		"mine":   {"sub": "sub-mine", "email": "a@example.com", "email_verified": true},
		"theirs": {"sub": "sub-c", "email": "c@example.com", "email_verified": true},
	})
	defer stop()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "grace"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	a := cookieOf(base)
	b, _, _ := signInAs(t, base, "grace", testPassword)
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	id := func(login string) (n int64) {
		d.QueryRow(`SELECT id FROM account WHERE login = ?`, login).Scan(&n)
		return
	}
	owner := func(subject string) (n int64) {
		d.QueryRow(`SELECT account FROM account_identity WHERE subject = ?`, subject).Scan(&n)
		return
	}
	idA, idB := id("harness"), id("grace")
	d.Exec(`INSERT INTO account (login, password, created_at, role, state) VALUES ('carol', '!', 'then', 'member', 'active')`)
	idC := id("carol")
	d.Exec(`INSERT INTO account_identity (account, provider, subject, email, linked_at) VALUES (?, 'google', 'sub-c', '', 'then')`, idC)
	token := "carol-session"
	hash := sha256.Sum256([]byte(token))
	at := time.Now().UTC().Format(time.RFC3339)
	d.Exec(`INSERT INTO session (token_hash, account_id, created_at, last_used_at) VALUES (?, ?, ?, ?)`, hash[:], idC, at, at)
	c := &http.Cookie{Name: auth.SessionCookie, Value: token}

	linkStart := func(session *http.Cookie) (*http.Response, *url.URL, *http.Cookie) {
		resp := oauthGet(t, port, testSite, "/api/oauth/google/start?link=1", session)
		loc, _ := resp.Location()
		return resp, loc, cookieNamed(resp, "sifty_oauth")
	}
	callback := func(state, code string, cookies ...*http.Cookie) string {
		resp := oauthGet(t, port, testSite, "/api/oauth/google/callback?code="+code+"&state="+url.QueryEscape(state), cookies...)
		return resp.Header.Get("Location")
	}
	if resp, _, _ := linkStart(nil); resp.StatusCode != 401 {
		t.Errorf("a link start without a session = %d, want 401", resp.StatusCode)
	}

	resp, loc, jar := linkStart(a)
	if resp.StatusCode != 302 || jar == nil {
		t.Fatalf("a link start with a session = %d, want a redirect", resp.StatusCode)
	}
	state := loc.Query().Get("state")
	parts := strings.Split(state, ".")
	parts[0] = strconv.FormatInt(idB, 10)
	if to := callback(strings.Join(parts, "."), "mine", jar); to != "/?signin=state" && to != "/?link=state" || owner("sub-mine") != 0 {
		t.Errorf("a state rewritten to another account = %s owned by %d, want refused and nothing linked", to, owner("sub-mine"))
	}
	if to := callback(state, "mine", jar, b); to != "/?link=google" || owner("sub-mine") != idA {
		t.Errorf("a link started by the first account and completed in the second's browser = %s owned by %d, want /?link=google and the first account %d, never %d", to, owner("sub-mine"), idA, idB)
	}

	_, loc, jar = linkStart(b)
	if to := callback(loc.Query().Get("state"), "theirs", jar); to != "/?link=taken" || owner("sub-c") != idC {
		t.Errorf("an identity of a third account = %s owned by %d, want /?link=taken and %d unchanged", to, owner("sub-c"), idC)
	}

	if text, status := callAs(t, base, c, "DELETE", "/api/session/identities/google", nil); status != 409 || owner("sub-c") != idC {
		t.Errorf("disconnecting the only way to sign in = %d %s, want 409 and the link kept", status, text)
	}
	if text, status := callAs(t, base, a, "DELETE", "/api/session/identities/google", nil); status != 204 || owner("sub-mine") != 0 {
		t.Errorf("disconnecting with a password = %d %s, want 204 and the link removed", status, text)
	}
}

func TestAProviderSignInWhileSignUpIsClosedJoinsTheWaitlistOnceWithoutAnAccount(t *testing.T) {
	_, dir, port, stop := providerServerWith(t, map[string]map[string]any{
		"known": {"sub": "sub-known", "email": "kim@example.com", "email_verified": true},
		"fresh": {"sub": "sub-fresh", "email": "new.person@example.com", "email_verified": true},
	}, "features:\n  signup: false\n")
	defer stop()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	d.Exec(`INSERT INTO account (login, password, created_at, role, state) VALUES ('login-known', '!', 'then', 'member', 'active')`)
	d.Exec(`INSERT INTO account_identity (account, provider, subject, email, linked_at) VALUES ((SELECT id FROM account WHERE login = 'login-known'), 'google', 'sub-known', '', 'then')`)

	signIn := func(code string) (string, *http.Cookie) {
		start := oauthGet(t, port, testSite, "/api/oauth/google/start")
		loc, err := start.Location()
		if err != nil {
			t.Fatalf("starting google: %v", err)
		}
		resp := oauthGet(t, port, testSite, "/api/oauth/google/callback?code="+code+"&state="+url.QueryEscape(loc.Query().Get("state")), cookieNamed(start, "sifty_oauth"))
		return resp.Header.Get("Location"), cookieNamed(resp, auth.SessionCookie)
	}

	for try := 1; try <= 2; try++ {
		to, session := signIn("fresh")
		var made, listed int
		d.QueryRow(`SELECT count(*) FROM account WHERE login = 'new.person@example.com'`).Scan(&made)
		d.QueryRow(`SELECT count(*) FROM waitlist WHERE email = 'new.person@example.com'`).Scan(&listed)
		if to != "/?signin=waitlisted" || session != nil || made != 0 || listed != 1 {
			t.Errorf("sign-in %d of an unknown identity while sign-up is closed = %s with session %v, %d accounts and %d waitlist rows, want /?signin=waitlisted, no session, no account and one row", try, to, session != nil, made, listed)
		}
	}
	if to, session := signIn("known"); to != "/" || session == nil {
		t.Errorf("a known identity while sign-up is closed = %s with session %v, want / with a session", to, session != nil)
	}
}
