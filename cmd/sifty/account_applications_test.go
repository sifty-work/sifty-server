package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

func callAs(t *testing.T, base string, who *http.Cookie, method, path string, body any) (string, int) {
	t.Helper()
	u, _ := url.Parse(base)
	port, _ := strconv.Atoi(u.Port())
	resp := siteSend(t, method, port, path, u.Host, nil, body, who)
	text, _ := io.ReadAll(resp.Body)
	return string(text), resp.StatusCode
}

func cookieOf(base string) *http.Cookie {
	u, _ := url.Parse(base)
	key, _ := harnessKeys.Load(u.Host)
	return key.(*http.Cookie)
}

var pathParam = regexp.MustCompile(`\{(id|form)\}`)

var withoutPersonalID = strings.Fields(`DELETE_/api/me/photo DELETE_/api/secrets/{name} DELETE_/api/session DELETE_/api/session/identities/{provider} DELETE_/api/sources PATCH_/api/me PATCH_/api/models
	PATCH_/api/sources PATCH_/api/vacancy-page PATCH_/api/web-search POST_/api/access-requests POST_/api/collection/start POST_/api/documents POST_/api/extension/fill POST_/api/facts/classify
	POST_/api/me/skills POST_/api/profiles POST_/api/providers/{name}/check POST_/api/qa POST_/api/session POST_/api/sources POST_/api/waitlist PUT_/api/me/photo PUT_/api/secrets/{name} PUT_/api/session/password
	PUT_/api/settings/file PUT_/api/sources/schedule`)

func TestNoRouteReachesAnotherAccountsData(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	ada := cookieOf(base)
	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "grace"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	_, signedIn := sessionCall(t, "POST", base, signInReq{Login: "grace", Password: testPassword}, nil)
	grace := signedIn.Cookies()[0]
	d, _ := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	defer d.Close()
	vacancy := insertFullVacancy(t, d, "https://example.com/jobs/1", "Backend Engineer", "Acme")
	for _, q := range []string{
		`UPDATE profile SET data='{"name":"ada-marker"}' WHERE account=1`,
		`INSERT INTO me (account, data) VALUES (1, '{"displayName":"ada-marker"}')`,
		`INSERT INTO document (id, account, name, kind, state, cv, text, created_at) VALUES (7, 1, 'ada-marker.pdf', 'pdf', 'ready', 1, 'Go', 'then')`,
		`INSERT INTO proposal (id, document_id, field, value, quote, created_at) VALUES (7, 7, 'skill', 'ada-marker', 'Go', 'then')`,
		`INSERT INTO qa (id, account, question, answer, created_at, updated_at) VALUES (7, 1, 'ada-marker?', 'yes', 'then', 'then')`,
		`INSERT INTO said (id, account, text, original, state, created_at) VALUES (7, 1, 'ada-marker', '', 'kept', 'then')`,
		`INSERT INTO exclusion (id, account, kind, value, norm, created) VALUES (7, 1, 'company', 'Acme', 'acme', 'then')`,
		`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ` + fmt.Sprint(vacancy) + `, 'applied', 'ada-marker', 'then')`,
		`INSERT INTO application (vacancy, applied_at, profile, profile_name) VALUES (` + fmt.Sprint(vacancy) + `, 'then', 1, 'ada-marker')`,
		`INSERT INTO shortlist_check (profile, vacancy, digest, result, created_at) VALUES (1, ` + fmt.Sprint(vacancy) + `, 'd', '{"answers":[]}', 'then')`,
		`INSERT INTO vacancy_seen (account, vacancy, seen_at) VALUES (1, ` + fmt.Sprint(vacancy) + `, 'then')`,
		`INSERT INTO application_form (id, account, vacancy, url, system, state, read_at) VALUES (7, 1, ` + fmt.Sprint(vacancy) + `, 'https://example.com/apply', 'page', 'read', 'then')`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) VALUES (7, 'story', 0, 'Story', 'long_text', 1, '["ada-marker answer"]', 'drafted')`,
		`INSERT INTO answer_version (form, key, position, answer, source, created_at) VALUES (7, 'story', 1, '["ada-marker answer"]', 'drafted', 'then')`,
	} {
		if _, err := d.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	mine := "account=1"
	byProfile := "profile IN (SELECT id FROM profile WHERE account=1)"
	owned := map[string]string{"me": mine, "profile": mine, "document": mine, "qa": mine, "said": mine, "exclusion": mine, "vacancy_seen": mine, "application_form": mine,
		"decision": byProfile, "application": byProfile, "shortlist_check": byProfile, "proposal": "document_id=7", "application_field": "form=7", "answer_version": "form=7"}
	tables := make([]string, 0, len(owned))
	for table := range owned {
		tables = append(tables, table)
	}
	slices.Sort(tables)
	dump := func() string {
		var all strings.Builder
		for _, table := range tables {
			where := owned[table]
			rows, err := d.Query(`SELECT * FROM ` + table + ` WHERE ` + where + ` ORDER BY 1, 2`)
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
				fmt.Fprintln(&all, table, vals)
			}
			rows.Close()
		}
		return all.String()
	}
	callAs(t, base, grace, "GET", "/api/profiles", nil)
	d.Exec(`UPDATE profile SET data='{"name":"Default","targetRoles":["Backend Engineer"]}' WHERE account=2`)
	before := dump()
	ids := map[string]string{"documents": "7", "proposals": "7", "qa": "7", "said": "7", "exclusions": "7", "admin": "7", "profiles": "1", "active-profile": "1", "vacancies": fmt.Sprint(vacancy), "extension": fmt.Sprint(vacancy)}

	page := fmt.Sprintf("/api/vacancies/%d/application", vacancy)
	if text, status := callAs(t, base, grace, "GET", page, nil); status != 200 || strings.Contains(text, "ada-marker") || !strings.Contains(text, `"fields":[]`) {
		t.Errorf("the application page of the second account = %d %s, want its own empty one", status, text)
	}
	list, _ := callAs(t, base, grace, "GET", "/api/vacancies", nil)
	if !strings.Contains(list, `"title":"Backend Engineer"`) || !strings.Contains(list, `"unread":true`) {
		t.Errorf("the second account's list = %s, want the company the first excludes, as new", list)
	}

	swept := 0
	for _, route := range server.Routes() {
		method, pattern, _ := strings.Cut(route.Pattern, " ")
		resource := strings.Split(pattern, "/")[2]
		var body any = map[string]any{}
		query := ""
		fields := map[string]bool{}
		if route.ReqType != nil && route.ReqType.Kind() == reflect.Struct {
			named := map[string]any{"profile": json.Number("1"), "id": json.Number(ids[resource]), "cv": true, "evidence": true, "kind": "word", "value": "spam", "text": "x", "message": "x", "state": "kept", "name": "taken", "answer": "x", "question": "x", "revision": 1, "values": []string{"x"}, "address": "a@example.test"}
			object := map[string]any{}
			for i := 0; i < route.ReqType.NumField(); i++ {
				name := server.JSONTagName(route.ReqType.Field(i))
				fields[name] = true
				if v, ok := named[name]; ok {
					object[name] = v
					query += "&" + name + "=" + fmt.Sprint(v)
				}
			}
			body = object
		} else if route.ReqType != nil {
			body = []map[string]any{{"label": "Why us?", "required": true, "options": []string{}}}
		}
		if !pathParam.MatchString(pattern) && !fields["profile"] && !fields["id"] {
			if method != "GET" && !slices.Contains(withoutPersonalID, method+"_"+pattern) {
				t.Errorf("%s is neither swept nor named as taking no personal id", route.Pattern)
			}
			continue
		}
		if ids[resource] == "" {
			t.Errorf("%s names an id of a kind this test does not know", route.Pattern)
			continue
		}
		swept++
		path := strings.ReplaceAll(pathParam.ReplaceAllString(pattern, ids[resource]), "{field}", "story") + "?" + query
		if method != "GET" {
			path = strings.TrimSuffix(path, "?"+query)
		}
		text, status := callAs(t, base, grace, method, path, body)
		if strings.Contains(text, "ada-marker") || (status != 404 && status != 409 && status/100 != 2) {
			t.Errorf("%s by the second account = %d %s, want 404 or its own rows, and none of the first account's data", route.Pattern, status, text)
		}
	}
	if swept < 25 {
		t.Errorf("only %d routes were swept", swept)
	}
	if got := dump(); got != before {
		t.Errorf("the first account's rows changed after the second account's calls:\n%s\nwas\n%s", got, before)
	}
	fill := map[string]any{"url": "https://example.com/jobs/1", "fields": []map[string]any{{"key": "story", "label": "Story", "kind": "long_text", "options": []string{}}}}
	for _, c := range []struct{ method, path string }{{"POST", "/api/extension/fill"}, {"GET", "/api/extension/cv"}} {
		if text, _ := callAs(t, base, grace, c.method, c.path, fill); strings.Contains(text, "ada-marker") {
			t.Errorf("%s by the second account = %s, want none of the first account's data", c.path, text)
		}
	}
	if text, _ := callAs(t, base, ada, "GET", page, nil); !strings.Contains(text, "ada-marker answer") {
		t.Errorf("the first account's own application page = %s, want its answer", text)
	}
}

type checkingModel struct {
	mu     sync.Mutex
	checks []string
}

func (m *checkingModel) Complete(_ context.Context, r models.Request) (models.Response, error) {
	if !strings.Contains(r.Prompt, "REQUIREMENTS TO DECIDE") {
		return models.Response{Text: `{"answers":[]}`}, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.checks = append(m.checks, r.Prompt)
	return germanReply(), nil
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestTwoAccountsDraftingOneVacancyKeepTheirOwnJobsAndAnswers(t *testing.T) {
	m := &checkingModel{}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.site.answer(200, ashbyForm)
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	accounts := auth.New(f.d, time.Now)
	id, err := accounts.Add(context.Background(), "grace", testPassword)
	if err != nil {
		t.Fatal(err)
	}
	token, _ := accounts.SignIn(context.Background(), "grace", testPassword, "127.0.0.1")
	ada, grace := cookieOf(f.base), &http.Cookie{Name: sessionCookie, Value: token}
	res, _ := f.d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Grace"}')`, id)
	graceProfile, _ := res.LastInsertId()
	callAs(t, f.base, ada, "PATCH", "/api/me", map[string]any{"legalName": "Ada Example", "skills": []map[string]any{{"name": "Go", "level": "Proficient"}}})
	callAs(t, f.base, grace, "PATCH", "/api/me", map[string]any{"legalName": "Grace Example", "skills": []map[string]any{{"name": "Rust", "level": "Proficient"}}})
	shortlist := func(who *http.Cookie, profile int64) {
		callAs(t, f.base, who, "POST", fmt.Sprintf("/api/vacancies/%d/decision", f.vacancy), map[string]any{"profile": profile, "from": "inbox", "to": "shortlist"})
	}
	state := func(who *http.Cookie) string {
		text, _ := callAs(t, f.base, who, "GET", fmt.Sprintf("/api/vacancies/%d/application", f.vacancy), nil)
		var view struct{ State string }
		json.Unmarshal([]byte(text), &view)
		return view.State
	}

	release, asked := f.site.holdData()
	shortlist(ada, 1)
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the form was not requested")
	}
	if a, g := state(ada), state(grace); a != "reading" || g == "reading" {
		t.Errorf("states while the first account's form is read = %q and %q, want reading only for the first", a, g)
	}
	release()
	shortlist(grace, graceProfile)
	waitFor(t, 5*time.Second, func() bool { return state(ada) == "ready" && state(grace) == "ready" })
	waitFor(t, 5*time.Second, func() bool {
		return scalar(t, f.d, `SELECT count(*) FROM job WHERE kind='shortlist_check' AND state='done'`) == "2"
	})

	if got, want := scalar(t, f.d, `SELECT group_concat(subject) FROM (SELECT subject FROM job WHERE kind='prepare' ORDER BY subject)`), fmt.Sprintf("%s,%s", formread.JobSubject(1, f.vacancy), formread.JobSubject(2, f.vacancy)); got != want {
		t.Errorf("reading jobs = %s, want one for each account: %s", got, want)
	}
	for who, names := range map[*http.Cookie][2]string{ada: {"Ada Example", "Grace Example"}, grace: {"Grace Example", "Ada Example"}} {
		if text, _ := callAs(t, f.base, who, "GET", fmt.Sprintf("/api/extension/fill/%d", f.vacancy), nil); !strings.Contains(text, names[0]) || strings.Contains(text, names[1]) {
			t.Errorf("answers of %s = %s, want its own name only", names[0], text)
		}
	}
	rust, golang := 0, 0
	for _, prompt := range m.checks {
		hasRust, hasGo := strings.Contains(prompt, "Rust (Proficient)"), strings.Contains(prompt, "Go (Proficient)")
		if hasRust == hasGo {
			t.Errorf("a Shortlist check prompt holds Rust %v and Go %v, want the data of one account", hasRust, hasGo)
		}
		rust, golang = rust+btoi(hasRust), golang+btoi(hasGo)
	}
	if rust == 0 || golang == 0 {
		t.Errorf("Shortlist checks sent %d prompts of the second account's My data and %d of the first's, want both", rust, golang)
	}

	if _, err := f.r.Enqueue(runner.Spec{Kind: formread.Kind, Subject: strconv.FormatInt(f.vacancy, 10)}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool {
		return scalar(t, f.d, fmt.Sprintf(`SELECT state FROM job WHERE kind='prepare' AND subject='%d'`, f.vacancy)) == "failed"
	})
}

func TestFormsAndReadMarksGoToTheLowestAccountAtStart(t *testing.T) {
	dir := t.TempDir()
	seed := openBefore(t, dir, "051")
	const at = `'2026-01-01T00:00:00Z'`
	for _, q := range []string{
		`INSERT INTO vacancy (id, identity, title, company, url, first_seen, last_seen, seen_at) VALUES (1, 'a|b', 'Engineer', 'Acme', 'https://example.com/jobs/1', ` + at + `, ` + at + `, ` + at + `), (2, 'c|d', 'Analyst', 'Globex', 'https://example.com/jobs/2', ` + at + `, ` + at + `, '')`,
		`INSERT INTO application_form (vacancy, url, state, read_at) VALUES (1, 'https://example.com/apply/1', 'read', ` + at + `), (2, 'https://example.com/apply/2', 'read', ` + at + `)`,
		`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) VALUES (1, 'story', 0, 'Story', 'long_text', 1, '["Mine"]', 'user'), (1, 'team', 1, 'Team', 'short_text', 0, '[]', ''), (2, 'story', 0, 'Story', 'long_text', 1, '[]', '')`,
		`INSERT INTO answer_version (form, key, position, answer, source, created_at) VALUES (1, 'story', 1, '["Mine"]', 'user', ` + at + `)`,
	} {
		if _, err := seed.Exec(q); err != nil {
			t.Fatalf("seed %q: %v", q, err)
		}
	}
	keys := `(SELECT group_concat(vacancy) FROM application_form) || '/' || (SELECT group_concat(form || key) FROM application_field) || '/' || (SELECT group_concat(form || key || position) FROM answer_version) || '/' || `
	before := scalar(t, seed, `SELECT `+keys+`(SELECT group_concat(id) FROM vacancy WHERE seen_at <> '')`)
	seed.Close()

	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "ada"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	d := startAndStop(t, dir)
	if after := scalar(t, d, `SELECT `+keys+`(SELECT group_concat(vacancy) FROM vacancy_seen)`); after != before {
		t.Errorf("keys of forms, fields, versions and read marks after the start = %s, want %s", after, before)
	}
	owned := `SELECT (SELECT count(*) FROM application_form WHERE account=1) || (SELECT count(*) FROM application_field f JOIN application_form a ON a.id=f.form WHERE a.account=1)
		|| (SELECT count(*) FROM answer_version v JOIN application_form a ON a.id=v.form WHERE a.account=1) || (SELECT count(*) FROM vacancy_seen WHERE account=1)`
	if got := scalar(t, d, owned); got != "2311" {
		t.Errorf("forms, fields, versions and read marks owned by the new account = %s, want 2, 3, 1 and 1", got)
	}
}
