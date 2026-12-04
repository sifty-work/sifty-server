package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/features"
)

func closedSignUpServer(t *testing.T, sender *mockSender) (base string, port int, accounts *auth.Store) {
	t.Helper()
	d := openTestDB(t)
	port = newSignupServerOn(t, d, sender, features.New(d, nil))
	return fmt.Sprintf("http://127.0.0.1:%d", port), port, auth.New(d, serveClock)
}

func TestFlagsWithoutASessionShowOnlyPublicFlags(t *testing.T) {
	base, port, _ := closedSignUpServer(t, &mockSender{})
	local := fmt.Sprintf("127.0.0.1:%d", port)

	resp := siteSend(t, "GET", port, "/api/flags", local, nil, nil, nil)
	var open struct{ Flags map[string]bool }
	json.NewDecoder(resp.Body).Decode(&open)
	if resp.StatusCode != 200 || len(open.Flags) == 0 {
		t.Fatalf("GET /api/flags without a session = %d %v, want 200 with the public flags", resp.StatusCode, open.Flags)
	}
	for name, on := range open.Flags {
		i := slices.IndexFunc(features.Registry, func(f features.Flag) bool { return f.Name == name })
		if i < 0 || !features.Registry[i].Public {
			t.Errorf("GET /api/flags without a session shows %s, which is not a public flag", name)
		}
		if on != features.Registry[i].Default {
			t.Errorf("%s without a session = %v, want its default %v", name, on, features.Registry[i].Default)
		}
	}
	if _, shown := open.Flags[features.SignUp]; !shown {
		t.Errorf("the sign-up flag is missing without a session: %v", open.Flags)
	}

	signed, status := apiGet(t, base, "/api/flags")
	all, _ := signed["flags"].(map[string]any)
	if status != 200 || len(all) != len(features.Registry) {
		t.Errorf("GET /api/flags with a session = %d %v, want every flag of the registry", status, signed)
	}
}

func TestSignUpIsClosedWhileTheFlagIsOff(t *testing.T) {
	clock := clockedServe(t)
	sender := &mockSender{}
	base, port, _ := closedSignUpServer(t, sender)
	request := func(challenge, nonce string) int {
		resp := siteSend(t, "POST", port, "/api/access-requests", testSite, map[string]string{"X-Real-IP": "203.0.113.7"},
			map[string]any{"email": "alice@example.com", "website": "", "challenge": challenge, "nonce": nonce}, nil)
		return resp.StatusCode
	}
	challenge := func() (string, string) {
		resp := siteSend(t, "GET", port, "/api/access/challenge", testSite, map[string]string{"X-Real-IP": "203.0.113.7"}, nil, nil)
		var out struct{ Challenge string }
		json.NewDecoder(resp.Body).Decode(&out)
		clock.Advance(4 * time.Second)
		for n := 0; ; n++ {
			sum := sha256.Sum256([]byte(out.Challenge + ":" + strconv.Itoa(n)))
			if sum[0] == 0 {
				return out.Challenge, strconv.Itoa(n)
			}
		}
	}

	c, n := challenge()
	resp := siteSend(t, "POST", port, "/api/access-requests", testSite, nil, map[string]any{"email": "alice@example.com", "website": "", "challenge": c, "nonce": n}, nil)
	var refused map[string]any
	json.NewDecoder(resp.Body).Decode(&refused)
	if resp.StatusCode != 503 || refused["error"] != "Sign-up is closed" {
		t.Fatalf("sign-up while closed = %d %v, want 503 Sign-up is closed", resp.StatusCode, refused)
	}
	resp = siteSend(t, "POST", port, "/api/access-requests/confirm", testSite, nil, map[string]any{"token": "anything", "password": "long-confirm-pass-24"}, nil)
	refused = nil
	json.NewDecoder(resp.Body).Decode(&refused)
	if resp.StatusCode != 503 || refused["error"] != "Sign-up is closed" {
		t.Fatalf("confirming while closed = %d %v, want 503 Sign-up is closed", resp.StatusCode, refused)
	}
	if sender.lastBody() != "" {
		t.Errorf("a mail was sent while sign-up is closed: %q", sender.lastBody())
	}

	if _, status := apiSend(t, "PATCH", base, "/api/admin/flags/signup", map[string]any{"global": true}); status != 204 {
		t.Fatalf("PATCH /api/admin/flags/signup = %d, want 204", status)
	}
	c, n = challenge()
	if status := request(c, n); status != 204 {
		t.Fatalf("sign-up after the administrator opened it = %d, want 204", status)
	}
	if sender.lastBody() == "" {
		t.Error("no confirmation mail was sent once sign-up was open")
	}
}

func TestAnAccountOverrideTurnsAFlagOnForThatAccountOnly(t *testing.T) {
	base, port, accounts := closedSignUpServer(t, &mockSender{})
	local := fmt.Sprintf("127.0.0.1:%d", port)
	ctx := context.Background()
	var ids [2]int64
	for i, login := range []string{"mia", "noah"} {
		id, err := accounts.Add(ctx, login, testPassword)
		if err != nil {
			t.Fatalf("add %s: %v", login, err)
		}
		ids[i] = id
		if err := accounts.Update(ctx, harnessID, id, auth.Change{}); err != nil {
			t.Fatalf("update %s: %v", login, err)
		}
	}
	signedIn := func(login string) bool {
		cookie, status, text := signInAs(t, base, login, testPassword)
		if status != 200 {
			t.Fatalf("%s signing in = %d %s", login, status, text)
		}
		resp := siteSend(t, "GET", port, "/api/flags", local, nil, nil, cookie)
		var out struct{ Flags map[string]bool }
		json.NewDecoder(resp.Body).Decode(&out)
		return out.Flags[features.SignUp]
	}

	if signedIn("mia") || signedIn("noah") {
		t.Fatal("sign-up is on for an account before any override was set")
	}
	if _, status := apiSend(t, "PATCH", base, "/api/admin/flags/signup", map[string]any{"accounts": []int64{ids[0]}}); status != 204 {
		t.Fatalf("PATCH accounts = %d, want 204", status)
	}
	if !signedIn("mia") {
		t.Error("the account with the override does not see the flag on")
	}
	if signedIn("noah") {
		t.Error("an account without the override sees the flag on")
	}
	resp := siteSend(t, "GET", port, "/api/flags", local, nil, nil, nil)
	var anyone struct{ Flags map[string]bool }
	json.NewDecoder(resp.Body).Decode(&anyone)
	if anyone.Flags[features.SignUp] {
		t.Error("an override turned the flag on for a request without a session")
	}
	text, status := callAs(t, base, cookieOf(base), "GET", "/api/admin/flags", nil)
	var states struct{ Flags []features.FlagState }
	json.NewDecoder(strings.NewReader(text)).Decode(&states)
	if status != 200 || len(states.Flags) == 0 || states.Flags[0].Name != "signup" || !slices.Equal(states.Flags[0].Accounts, []int64{ids[0]}) || states.Flags[0].Global {
		t.Errorf("GET /api/admin/flags = %d %s, want the one override and a closed global value", status, text)
	}
	if _, status := apiSend(t, "PATCH", base, "/api/admin/flags/signup", map[string]any{"accounts": []int64{9999}}); status != 404 {
		t.Errorf("PATCH with an unknown account = %d, want 404", status)
	}
	if _, status := apiSend(t, "PATCH", base, "/api/admin/flags/nothing", map[string]any{"global": true}); status != 404 {
		t.Errorf("PATCH an unknown flag = %d, want 404", status)
	}
}

func TestAFlagSetInTheConfigIsLockedAndCannotBeChanged(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte("features:\n  signup: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	port, cancel := startServer(t, dir, true, "--site", testSite)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)

	if body, status := apiSend(t, "PATCH", base, "/api/admin/flags/signup", map[string]any{"global": false}); status != 409 {
		t.Fatalf("PATCH a locked flag = %d %v, want 409", status, body)
	} else if msg, _ := body["error"].(string); !strings.Contains(msg, "settings file") {
		t.Errorf("the refusal %q does not say the settings file holds the flag", msg)
	}
	text, status := callAs(t, base, cookieOf(base), "GET", "/api/admin/flags", nil)
	var states struct{ Flags []features.FlagState }
	json.NewDecoder(strings.NewReader(text)).Decode(&states)
	if status != 200 || len(states.Flags) == 0 || states.Flags[0].Name != "signup" || !states.Flags[0].Locked || !states.Flags[0].Global {
		t.Errorf("GET /api/admin/flags = %d %s, want signup locked and on", status, text)
	}
	resp := siteSend(t, "GET", port, "/api/flags", fmt.Sprintf("127.0.0.1:%d", port), nil, nil, nil)
	var out struct{ Flags map[string]bool }
	json.NewDecoder(resp.Body).Decode(&out)
	if !out.Flags[features.SignUp] {
		t.Errorf("a flag set on in the settings file reads %v without a session", out.Flags)
	}
}
