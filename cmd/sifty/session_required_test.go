package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/sifty-works/sifty-server/extension"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/server"
)

var routeParam = regexp.MustCompile(`\{[^}]*\}`)

func TestEveryAPIRouteRefusesARequestWithoutASession(t *testing.T) {
	port, cancel := startServer(t, t.TempDir(), true)
	defer cancel()
	local := fmt.Sprintf("127.0.0.1:%d", port)
	send := func(method, path string) (int, string) {
		resp := siteSend(t, method, port, path, local, nil, struct{}{}, nil)
		text, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(text)
	}

	routes := server.Routes()
	if len(routes) < 50 {
		t.Fatalf("the route registry holds %d routes, want the whole API", len(routes))
	}
	for _, route := range routes {
		method, pattern, _ := strings.Cut(route.Pattern, " ")
		path := routeParam.ReplaceAllString(pattern, "1")
		switch {
		case strings.HasPrefix(path, "/api/session"):
		case route.Pattern == "GET /api/access/challenge" || route.Pattern == "POST /api/access-requests" || route.Pattern == "POST /api/access-requests/confirm" || route.Pattern == "POST /api/waitlist":
			if status, body := send(method, path); status == 401 {
				t.Errorf("%s without a session = %d %s, want an answer", route.Pattern, status, body)
			}
		case strings.HasPrefix(route.Pattern, "GET /api/oauth/"):
			if status, body := send(method, strings.Replace(pattern, "{provider}", "google", 1)); status == 401 {
				t.Errorf("%s without a session = %d %s, want an answer", route.Pattern, status, body)
			}
		case route.Pattern == "GET /api/version" || route.Pattern == "GET /api/flags":
			if status, _ := send(method, path); status != 200 {
				t.Errorf("%s without a session = %d, want 200", route.Pattern, status)
			}
		default:
			if status, body := send(method, path); status != 401 || !strings.Contains(body, `"error"`) {
				t.Errorf("%s without a session = %d %s, want 401 with an error", route.Pattern, status, body)
			}
		}
	}
	for _, c := range []struct{ method, path string }{{"GET", "/api/not-a-route"}, {"DELETE", "/api/status"}, {"POST", "/api/access/challenge"}, {"GET", "/api/access-requests"}, {"DELETE", "/api/access-requests"}, {"GET", "/api/waitlist"}, {"DELETE", "/api/waitlist"}, {"GET", "/api/extension/../status"}} {
		if status, _ := send(c.method, c.path); status != 401 {
			t.Errorf("%s %s without a session = %d, want 401", c.method, c.path, status)
		}
	}
}

func TestAFailedSessionLookupIsAnErrorNotASession(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	database, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer database.Close()
	if _, err := database.Exec(`DROP TABLE session`); err != nil {
		t.Fatalf("drop the session table: %v", err)
	}
	body, status := apiGet(t, fmt.Sprintf("http://127.0.0.1:%d", port), "/api/status")
	if text, _ := body["error"].(string); status != 500 || !strings.Contains(text, "see log #") {
		t.Errorf("a request with a cookie while the session table is unreadable = %d %v, want 500 with a log id", status, body)
	}
}

const testSite = "www.example.com"

func siteSend(t *testing.T, method string, port int, path, host string, headers map[string]string, body any, cookie *http.Cookie) *http.Response {
	t.Helper()
	payload, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, fmt.Sprintf("http://127.0.0.1:%d%s", port, path), bytes.NewReader(payload))
	req.Host = host
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	resp, err := bare.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	text, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(text))
	return resp
}

func TestTheSiteIsAnsweredOnlyWithASessionAndItsCookieIsSecure(t *testing.T) {
	port, cancel := startServer(t, t.TempDir(), true, "--site", testSite)
	defer cancel()
	siteOrigin := map[string]string{"Origin": "https://" + testSite}

	if got := siteSend(t, "GET", port, "/api/status", testSite, siteOrigin, nil, nil).StatusCode; got != 401 {
		t.Errorf("the site without a session = %d, want 401", got)
	}
	signIn := siteSend(t, "POST", port, "/api/session", testSite, siteOrigin, signInReq{Login: "harness", Password: harnessPassword}, nil)
	var cookie *http.Cookie
	for _, c := range signIn.Cookies() {
		if c.Name == auth.SessionCookie {
			cookie = c
		}
	}
	if signIn.StatusCode != 200 || cookie == nil || !cookie.Secure {
		t.Fatalf("sign-in on the site = %d with cookie %+v, want 200 and a Secure cookie", signIn.StatusCode, cookie)
	}
	if got := siteSend(t, "GET", port, "/api/status", testSite, siteOrigin, nil, cookie).StatusCode; got != 200 {
		t.Errorf("the site with a session = %d, want 200", got)
	}

	other, stop := startServer(t, t.TempDir(), true)
	defer stop()
	if got := siteSend(t, "GET", other, "/api/status", testSite, nil, nil, cookie).StatusCode; got != 403 {
		t.Errorf("the site's Host without --site = %d, want 403", got)
	}
}

func TestExtensionRoutesNeedASessionOnEveryHost(t *testing.T) {
	port, cancel := startServer(t, t.TempDir(), true, "--site", testSite)
	defer cancel()
	origin, err := extension.Origin()
	if err != nil {
		t.Fatal(err)
	}
	for _, host := range []string{fmt.Sprintf("127.0.0.1:%d", port), testSite} {
		from := map[string]string{"Origin": origin}
		if got := siteSend(t, "POST", port, "/api/extension/fill", host, from, nil, nil).StatusCode; got != 401 {
			t.Errorf("the extension's origin on %s without a session = %d, want 401", host, got)
		}
		signIn := siteSend(t, "POST", port, "/api/session", host, nil, signInReq{Login: "harness", Password: harnessPassword}, nil)
		var cookie *http.Cookie
		for _, c := range signIn.Cookies() {
			if c.Name == auth.SessionCookie {
				cookie = c
			}
		}
		if cookie == nil {
			t.Fatalf("sign-in on %s = %d without a cookie", host, signIn.StatusCode)
		}
		if got := siteSend(t, "POST", port, "/api/extension/fill", host, from, nil, cookie).StatusCode; got == 401 || got == 403 {
			t.Errorf("the extension's origin on %s with a session = %d, want it answered", host, got)
		}
	}
}

func TestForwardedAddressCountsOnlyFromTheProxyOfTheSite(t *testing.T) {
	port, cancel := startServer(t, t.TempDir(), true, "--site", testSite)
	defer cancel()
	round := 0
	failures := func(host, origin string, address func(int) string) int {
		last := 0
		round++
		for i := range 6 {
			headers := map[string]string{"X-Real-IP": address(i)}
			if origin != "" {
				headers["Origin"] = origin
			}
			last = siteSend(t, "POST", port, "/api/session", host, headers, signInReq{Login: fmt.Sprintf("nobody%d-%d", round, i), Password: "wrong"}, nil).StatusCode
		}
		return last
	}
	different := func(i int) string { return fmt.Sprintf("203.0.113.%d", i+1) }
	if got := failures(fmt.Sprintf("127.0.0.1:%d", port), "", different); got != 429 {
		t.Errorf("sixth failure on the local address with a different X-Real-IP each time = %d, want 429", got)
	}
	if got := failures(testSite, "https://"+testSite, different); got != 401 {
		t.Errorf("sixth failure on the site from five different forwarded addresses = %d, want 401", got)
	}
	if got := failures(testSite, "https://"+testSite, func(int) string { return "198.51.100.7" }); got != 429 {
		t.Errorf("sixth failure on the site from one forwarded address = %d, want 429", got)
	}
}
