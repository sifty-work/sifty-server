package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
)

func clockedServe(t *testing.T) *testClock {
	t.Helper()
	clock := newTestClock()
	wasClock, wasBits := serveClock, auth.ChallengeBits
	serveClock, auth.ChallengeBits = clock.Now, 8
	t.Cleanup(func() { serveClock, auth.ChallengeBits = wasClock, wasBits })
	return clock
}

func signInAs(t *testing.T, base, login, password string) (*http.Cookie, int, string) {
	t.Helper()
	u, _ := url.Parse(base)
	port, _ := strconv.Atoi(u.Port())
	resp := siteSend(t, "POST", port, "/api/session", u.Host, nil, signInReq{Login: login, Password: password}, nil)
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	text, _ := body["error"].(string)
	if cookies := resp.Cookies(); len(cookies) > 0 {
		return cookies[0], resp.StatusCode, text
	}
	return nil, resp.StatusCode, text
}

func makeMember(t *testing.T, base, dir, login string) (int64, *http.Cookie) {
	t.Helper()
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open db for makeMember: %v", err)
	}
	defer d.Close()
	id, err := auth.New(d, time.Now).Add(context.Background(), login, testPassword)
	if err != nil {
		t.Fatalf("add %s: %v", login, err)
	}
	if _, err := d.Exec(`UPDATE account SET role = 'member', state = 'active', email = ? WHERE id = ?`, login+"@example.com", id); err != nil {
		t.Fatalf("update %s: %v", login, err)
	}
	if _, err := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Default"}')`, id); err != nil {
		t.Fatalf("insert profile for %s: %v", login, err)
	}
	cookie, status, text := signInAs(t, base, login, testPassword)
	if status != 200 {
		t.Fatalf("%s signing in after creation = %d %s, want 200", login, status, text)
	}
	return id, cookie
}

func TestAMemberIsRefusedEveryAdministratorRoute(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	admin := cookieOf(base)
	_, member := makeMember(t, base, dir, "mallory")
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	vacancy := insertFullVacancy(t, d, "https://example.com/jobs/1", "Backend Engineer", "Acme")
	d.Exec(`INSERT INTO job (kind, subject, priority, state, error, not_before, created, updated) VALUES (?, ?, 0, 'queued', '', '2999-01-01T00:00:00Z', 'then', 'then')`, formread.AnswerKind, formread.JobSubject(1, vacancy))
	dump := func() string {
		var all strings.Builder
		for _, q := range []string{`SELECT id, login, role, state, temporary FROM account`, `SELECT id FROM vacancy`, `SELECT kind, subject, state FROM job`} {
			rows, err := d.Query(q)
			if err != nil {
				t.Fatal(err)
			}
			cols, _ := rows.Columns()
			for rows.Next() {
				vals := make([]any, len(cols))
				ptrs := make([]any, len(cols))
				for i := range vals {
					ptrs[i] = &vals[i]
				}
				rows.Scan(ptrs...)
				fmt.Fprintln(&all, vals)
			}
			rows.Close()
		}
		settings, _ := os.ReadFile(filepath.Join(dir, "sifty.yaml"))
		return all.String() + string(settings)
	}
	before := dump()

	sections := []string{"/api/admin/", "/api/collection", "/api/providers", "/api/settings", "/api/web-search", "/api/logs", "/api/models", "/api/vacancy-page", "/api/sources"}
	guarded := 0
	for _, route := range server.Routes() {
		method, pattern, _ := strings.Cut(route.Pattern, " ")
		inSection := slices.ContainsFunc(sections, func(s string) bool { return strings.HasPrefix(pattern, s) }) && route.Pattern != "GET /api/sources"
		if inSection || route.Pattern == "DELETE /api/vacancies/{id}" {
			guarded++
			if !route.Admin {
				t.Errorf("%s is in a settings section and carries no administrator mark", route.Pattern)
			}
		}
		if !route.Admin {
			continue
		}
		path := strings.NewReplacer("{id}", strconv.FormatInt(vacancy, 10), "{name}", "x").Replace(pattern)
		text, status := callAs(t, base, member, method, path, map[string]any{})
		if status != 403 || !strings.Contains(text, "Only an administrator can do this.") {
			t.Errorf("%s by a member = %d %s, want 403", route.Pattern, status, text)
		}
	}
	if guarded < 22 {
		t.Errorf("only %d routes of the settings sections were found", guarded)
	}
	for _, path := range []string{"/api/sources", "/api/reference", "/api/facts/sources", "/api/exclusions", "/api/work", "/api/status"} {
		if text, status := callAs(t, base, member, "GET", path, nil); status != 200 {
			t.Errorf("GET %s by a member = %d %s, want it open", path, status, text)
		}
	}
	waiting := func(who *http.Cookie) string {
		text, _ := callAs(t, base, who, "GET", "/api/work", nil)
		return text
	}
	if text := waiting(admin); !strings.Contains(text, formread.AnswerKind) {
		t.Errorf("the administrator's work list = %s, want its queued draft", text)
	}
	if text := waiting(member); strings.Contains(text, formread.AnswerKind) {
		t.Errorf("a member's work list = %s, want none of the administrator's jobs", text)
	}
	if got := dump(); got != before {
		t.Errorf("the rows changed after the member's calls:\n%s\nwas\n%s", got, before)
	}
}

func TestATemporaryPasswordReachesOnlyTheChangeAndTheChangeKeepsOnlyThisSession(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	admin := cookieOf(base)
	id, earlier := makeMember(t, base, dir, "tempest")
	text, status := callAs(t, base, admin, "POST", fmt.Sprintf("/api/admin/accounts/%d/reset-password", id), map[string]any{})
	var reset struct{ Password string }
	json.Unmarshal([]byte(text), &reset)
	if status != 200 || len(reset.Password) != 16 {
		t.Fatalf("resetting a password = %d %s, want 200 with a generated password of 16 characters", status, text)
	}
	if _, status := callAs(t, base, earlier, "GET", "/api/profiles", nil); status != 401 {
		t.Errorf("the member's session from before the reset = %d, want 401", status)
	}
	temporary, status, text := signInAs(t, base, "tempest", reset.Password)
	if status != 200 {
		t.Fatalf("signing in with the temporary password = %d %s, want 200", status, text)
	}
	extra, extraStatus, _ := signInAs(t, base, "tempest", reset.Password)
	if extraStatus != 200 || extra == nil {
		t.Fatalf("opening a second session for the account = %d, want 200 with a cookie", extraStatus)
	}
	for _, path := range []string{"/api/profiles", "/api/status", "/api/me"} {
		if text, status := callAs(t, base, temporary, "GET", path, nil); status != 403 || !strings.Contains(text, "Change your temporary password first.") {
			t.Errorf("GET %s with a temporary password = %d %s, want 403 to change it first", path, status, text)
		}
	}
	if text, _ := callAs(t, base, temporary, "GET", "/api/session", nil); !strings.Contains(text, `"mustChangePassword":true`) {
		t.Errorf("the session with a temporary password = %s, want mustChangePassword", text)
	}
	change := func(current, next string) (string, int) {
		return callAs(t, base, temporary, "PUT", "/api/session/password", map[string]any{"current": current, "new": next})
	}
	if text, status := change("not the password", "a brand new password"); status != 422 || !strings.Contains(text, "The current password is wrong.") {
		t.Errorf("a change with a wrong current password = %d %s, want 422", status, text)
	}
	if _, status := change(reset.Password, "short"); status != 422 {
		t.Errorf("a new password under 12 characters = %d, want 422", status)
	}
	u, _ := url.Parse(base)
	resp := siteSend(t, "PUT", port, "/api/session/password", u.Host, nil, map[string]any{"current": reset.Password, "new": "a brand new password"}, temporary)
	if resp.StatusCode != 204 || len(resp.Cookies()) != 1 {
		t.Fatalf("the change = %d with %d cookies, want 204 and a new cookie", resp.StatusCode, len(resp.Cookies()))
	}
	if _, status := callAs(t, base, resp.Cookies()[0], "GET", "/api/profiles", nil); status != 200 {
		t.Errorf("the new session after the change = %d, want 200", status)
	}
	if _, status := callAs(t, base, extra, "GET", "/api/profiles", nil); status != 401 {
		t.Errorf("the second session of the account after the change = %d, want 401", status)
	}
	if _, status := callAs(t, base, admin, "GET", "/api/session", nil); status != 200 {
		t.Errorf("the administrator's session after the change = %d, want 200", status)
	}
	if _, status, _ := signInAs(t, base, "tempest", reset.Password); status != 401 {
		t.Errorf("signing in with the old temporary password after the change = %d, want 401", status)
	}
	if cookie, status, _ := signInAs(t, base, "tempest", "a brand new password"); status != 200 || cookie == nil {
		t.Errorf("signing in with the new password = %d, want 200", status)
	}
}

func TestADisabledOrDeletedAccountLosesItsSessionsAndADeletedOneItsData(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	admin := cookieOf(base)
	id, member := makeMember(t, base, dir, "doomed")
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	one := func(query string, args ...any) string {
		var out string
		d.QueryRow(query, args...).Scan(&out)
		return out
	}
	adminID, _ := strconv.ParseInt(one(`SELECT id FROM account WHERE login='harness'`), 10, 64)
	callAs(t, base, member, "GET", "/api/profiles", nil)
	vacancy := insertFullVacancy(t, d, "https://example.com/jobs/1", "Backend Engineer", "Acme")
	profiles, docs := map[int64]string{}, map[int64]int64{}
	seed := func(account int64) {
		profile := one(`SELECT id FROM profile WHERE account=?`, account)
		res, err := d.Exec(`INSERT INTO document (account, name, kind, state, cv, text, created_at) VALUES (?, 'cv.txt', 'text', 'ready', 1, 'Go', 'then')`, account)
		if err != nil {
			t.Fatal(err)
		}
		doc, _ := res.LastInsertId()
		profiles[account], docs[account] = profile, doc
		os.MkdirAll(filepath.Join(dir, filesDirName, strconv.FormatInt(account, 10)), 0o700)
		os.WriteFile(filepath.Join(dir, filesDirName, strconv.FormatInt(account, 10), "cv.txt"), []byte("Go"), 0o600)
		for _, q := range []string{
			fmt.Sprintf(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (%s, %d, 'applied', '', 'then')`, profile, vacancy),
			fmt.Sprintf(`INSERT INTO application (vacancy, applied_at, profile, profile_name) VALUES (%d, 'then', %s, 'x')`, vacancy, profile),
		} {
			if _, err := d.Exec(q); err != nil {
				t.Fatal(err)
			}
		}
		for kind, subject := range map[string]string{formread.AnswerKind: formread.JobSubject(account, vacancy), "shortlist_check": profile + "/" + strconv.FormatInt(vacancy, 10), "analyze_document": strconv.FormatInt(doc, 10)} {
			d.Exec(`INSERT INTO job (kind, subject, priority, state, error, not_before, created, updated) VALUES (?, ?, 0, 'queued', '', '2999-01-01T00:00:00Z', 'then', 'then')`, kind, subject)
		}
	}
	owned := func(account int64) string {
		return one(`SELECT (SELECT count(*) FROM profile WHERE account=?1) || ' ' || (SELECT count(*) FROM document WHERE account=?1) || ' ' || (SELECT count(*) FROM decision WHERE profile=?2) || ' ' || (SELECT count(*) FROM application WHERE profile=?2) || ' ' ||
			(SELECT count(*) FROM job WHERE subject IN (?1 || ':' || ?4, ?2 || '/' || ?4, CAST(?3 AS TEXT)))`, account, profiles[account], docs[account], vacancy)
	}
	seed(adminID)
	seed(id)
	if got, want := owned(id), "1 1 1 1 3"; got != want {
		t.Fatalf("the member's rows before anything = %q, want %q", got, want)
	}
	adminRows := owned(adminID)
	patch := func(change map[string]any) int {
		_, status := callAs(t, base, admin, "PATCH", fmt.Sprintf("/api/admin/accounts/%d", id), change)
		return status
	}

	if status := patch(map[string]any{"disabled": true}); status != 204 {
		t.Fatalf("disabling = %d, want 204", status)
	}
	if _, status := callAs(t, base, member, "GET", "/api/profiles", nil); status != 401 {
		t.Errorf("a disabled member's session = %d, want 401", status)
	}
	if _, status, text := signInAs(t, base, "doomed", testPassword); status != 401 || text != "Wrong login or password" {
		t.Errorf("a disabled member signing in = %d %q, want 401 wrong login", status, text)
	}
	if status := patch(map[string]any{"disabled": false}); status != 204 {
		t.Fatalf("enabling = %d, want 204", status)
	}
	if _, status := callAs(t, base, member, "GET", "/api/profiles", nil); status != 401 {
		t.Errorf("the session from before disabling, after enabling = %d, want 401: disabling ends sessions", status)
	}
	if got := owned(id); got != "1 1 1 1 3" {
		t.Errorf("the member's rows after disabling and enabling = %q, want them kept", got)
	}

	if _, status := callAs(t, base, admin, "PATCH", fmt.Sprintf("/api/admin/accounts/%d", adminID), map[string]any{"disabled": true}); status != 409 {
		t.Errorf("an administrator disabling itself = %d, want 409", status)
	}
	if text, status := callAs(t, base, admin, "DELETE", fmt.Sprintf("/api/admin/accounts/%d", adminID), nil); status != 409 || !strings.Contains(text, "You cannot disable or delete your own account.") {
		t.Errorf("an administrator deleting itself = %d %s, want 409", status, text)
	}

	if text, status := callAs(t, base, admin, "DELETE", fmt.Sprintf("/api/admin/accounts/%d", id), nil); status != 204 {
		t.Fatalf("deleting = %d %s, want 204", status, text)
	}
	if got := owned(id); got != "0 0 0 0 0" {
		t.Errorf("the deleted member's rows = %q, want none", got)
	}
	if one(`SELECT count(*) FROM account WHERE id=?`, id) != "0" {
		t.Errorf("the deleted account is still there")
	}
	if _, err := os.Stat(filepath.Join(dir, filesDirName, strconv.FormatInt(id, 10))); !os.IsNotExist(err) {
		t.Errorf("the deleted member's folder: %v, want it removed", err)
	}
	if _, err := os.Stat(filepath.Join(dir, filesDirName, strconv.FormatInt(adminID, 10), "cv.txt")); err != nil {
		t.Errorf("the administrator's folder: %v, want it kept", err)
	}
	if got := owned(adminID); got != adminRows {
		t.Errorf("the administrator's rows = %q, want %q", got, adminRows)
	}
}

func TestPersonalWorkNeverRunsOnInstanceProvider(t *testing.T) {
	f := newFormFixOnWithCheck(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", func(d *db.DB, store *config.Store) modelSource {
		return models.NewGate(d, store, false, nil, nil)
	}, filepath.Join(t.TempDir(), "sifty.yaml"))
	f.site.answer(200, ashbyForm)
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	accounts := auth.New(f.d, time.Now)
	id, err := accounts.Add(t.Context(), "grace", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	f.d.Exec(`UPDATE account SET role='member' WHERE id=?`, id)
	res, _ := f.d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Grace","targetRoles":["Backend Engineer"]}')`, id)
	profile, _ := res.LastInsertId()
	f.d.Exec(`INSERT INTO said (account, text, original, state, created_at) VALUES (?, 'I speak German', '', 'kept', 'then')`, id)
	f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (?, ?, 'shortlist', '', '2026-01-01T00:00:00Z')`, profile, f.vacancy)
	token, _, _ := accounts.SignIn(t.Context(), "grace", testPassword, "127.0.0.1")
	grace, admin := &http.Cookie{Name: sessionCookie, Value: token}, cookieOf(f.base)

	const refusal = "Add your key in the Sifty extension (Settings › Models)."

	read := insertFullVacancy(t, f.d, "https://jobs.ashbyhq.com/stackworks/6f5e4d3c-2b1a-4098-8765-4321fedcba98", "Platform Engineer", "Stackworks")
	if body, status := callAs(t, f.base, grace, "POST", fmt.Sprintf("/api/vacancies/%d/application/retry", read), nil); status != 403 || !strings.Contains(body, refusal) {
		t.Errorf("prepare (retry) = %d %s, want 403 with the refusal", status, body)
	}

	docRes, _ := f.d.Exec(`INSERT INTO document (account, name, kind, state, state_reason, text, created_at) VALUES (?, 'cv.txt', 'txt', 'ready', '', 'Go engineer', 'then')`, id)
	docID, _ := docRes.LastInsertId()

	if body, status := callAs(t, f.base, grace, "POST", fmt.Sprintf("/api/documents/%d/analyze", docID), nil); status != 403 || !strings.Contains(body, refusal) {
		t.Errorf("analyze_document = %d %s, want 403 with the refusal", status, body)
	}
	if body, status := callAs(t, f.base, grace, "POST", "/api/facts/classify", nil); status != 403 || !strings.Contains(body, refusal) {
		t.Errorf("classify_facts = %d %s, want 403 with the refusal", status, body)
	}
	ts := time.Now().UTC().Format(time.RFC3339)
	for _, row := range []struct{ kind, subject string }{
		{"shortlist_check", fmt.Sprintf("%d/%d", profile, f.vacancy)},
		{"analyze_document", strconv.FormatInt(docID, 10)},
		{"classify_facts", strconv.FormatInt(id, 10)},
	} {
		f.d.Exec(`INSERT INTO job (kind,subject,priority,state,attempts,not_before,progress,error,params,created,updated) VALUES (?,?,0,'queued',0,?,'{}','',NULL,?,?)`, row.kind, row.subject, ts, ts, ts)
		var kstate, kerr string
		waitFor(t, 10*time.Second, func() bool {
			f.d.QueryRow(`SELECT state, error FROM job WHERE kind=? AND subject=?`, row.kind, row.subject).Scan(&kstate, &kerr)
			return kstate != "" && kstate != "queued" && kstate != "running"
		})
		if !strings.Contains(kerr, refusal) {
			t.Errorf("%s job ended %q %q, want the refusal", row.kind, kstate, kerr)
		}
	}

	formRes, formErr := f.d.Exec(`INSERT OR REPLACE INTO application_form (account, vacancy, url, system, state, reason, read_at, employer_text) VALUES (?, ?, 'https://jobs.ashbyhq.com/stackworks/apply', 'ashby', 'read', '', 'then', '')`, id, read)
	if formErr != nil {
		t.Fatalf("seed application_form: %v", formErr)
	}
	formID, _ := formRes.LastInsertId()
	if _, fieldErr := f.d.Exec(`INSERT INTO application_field (form, key, position, label, kind, required, options, answer, source, note, asks, sources, ready, revision, removed, changed) VALUES (?, 'story', 1, 'Tell us about yourself', 'long_text', 0, '[]', '[]', 'user', '', '[]', '[]', 0, 0, 0, 0)`, formID); fieldErr != nil {
		t.Fatalf("seed application_field: %v", fieldErr)
	}
	if body, status := callAs(t, f.base, grace, "POST", fmt.Sprintf("/api/vacancies/%d/application/fields/story/revise", read), map[string]any{"message": "Please make it shorter.", "asked": "", "askedAbout": "", "values": []string{}, "revision": 0}); status != 403 || !strings.Contains(body, refusal) {
		t.Errorf("revise = %d %s, want 403 with the refusal", status, body)
	}

	if _, status := callAs(t, f.base, grace, "PATCH", "/api/account/models", map[string]any{
		"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o", "allowPaidBulk": false, "dailyLimit": 0,
	}); status != 200 {
		t.Fatalf("PATCH /api/account/models = %d, want 200", status)
	}
	graceText, graceStatus := callAs(t, f.base, grace, "GET", "/api/account/models", nil)
	if graceStatus != 200 || !strings.Contains(graceText, `"provider":"openai"`) {
		t.Errorf("GET /api/account/models as grace = %d %s, want 200 with provider openai", graceStatus, graceText)
	}
	adminText, adminStatus := callAs(t, f.base, admin, "GET", "/api/account/models", nil)
	if adminStatus != 200 || strings.Contains(adminText, `"provider":"openai"`) {
		t.Errorf("GET /api/account/models as admin = %d %s, want 200 with empty provider (critical 12: account isolation)", adminStatus, adminText)
	}
	_, patchStatus := callAs(t, f.base, grace, "PATCH", "/api/account/models", map[string]any{
		"provider": "openai", "apiKey": "sk-test-invented-key",
	})
	if patchStatus != 200 {
		t.Errorf("PATCH with extra apiKey field = %d, want 200 (field must be silently ignored)", patchStatus)
	}
	var rowCount int
	f.d.QueryRow(`SELECT count(*) FROM account_setting WHERE value='sk-test-invented-key'`).Scan(&rowCount)
	if rowCount != 0 {
		t.Errorf("account_setting has %d rows with the api key value, want none (key must never reach the server)", rowCount)
	}
}
