package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

var oldSwitch = regexp.MustCompile(`"models":\s*(true|false)`)

type keylessSource struct {
	readySource
	gate *models.Gate
}

func (s keylessSource) ForAccount(kind, class string, account int64, vacancy ...int64) models.Model {
	return s.gate.ForAccount(kind, class, account, vacancy...)
}

type modelsFix struct {
	formFix
	accounts *auth.Store
	asked    *countingModel
	admin    *http.Cookie
	src      modelSource
}

func newModelsFix(t *testing.T) modelsFix {
	t.Helper()
	d := openTestDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := runner.New(d, nil, time.Now, logger)
	site := &formSite{prefix: "https://jobs.ashbyhq.com/api/non-user-graphql", status: 200}
	asked := &countingModel{}
	ready := &atomic.Bool{}
	ready.Store(true)
	var gate *models.Gate
	src := registerKindsOn(t, r, d, func(d *db.DB, store *config.Store) modelSource {
		gate = models.NewGate(d, store, false, nil, logger)
		return keylessSource{readySource{fixedModel{asked}, ready}, gate}
	}, filepath.Join(t.TempDir(), "sifty.yaml"), catalog.New(d, time.Now), time.Now, site)
	accounts := addHarnessAccount(t, d)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(server.Options{
		Version: "test", Port: l.Addr().(*net.TCPAddr).Port, Logger: logger, BinaryUploadPaths: []string{"/api/documents"}, Session: hasSession(accounts),
	}, func(mux *http.ServeMux) {
		registerAllRoutes(mux, logger, gate, d, time.Now, nil, nil, nil, func() {}, t.TempDir(), candidate.Readers{}, collect.New(nil, nil, nil, nil, nil, false, nil, logger), r, nil, t.TempDir(), nil, nil, src, nil, accounts, "", nil, features.New(d, nil),
			func(ctx context.Context, account int64) bool { return auth.HasOwnModel(ctx, d, account) })
	})
	ts := httptest.NewUnstartedServer(h)
	ts.Listener = l
	ts.Start()
	t.Cleanup(ts.Close)
	signInHarness(t, l.Addr().String(), accounts)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go r.Start(ctx)
	insertProfile(t, d, 1, "Backend Engineer")
	f := formFix{d: d, r: r, base: ts.URL, site: site, vacancy: insertFullVacancy(t, d, ashbyPage, "Backend Engineer", "Stackworks")}
	return modelsFix{f, accounts, asked, cookieOf(ts.URL), src}
}

func (f modelsFix) member(t *testing.T, login string, oldSwitch int) (int64, *http.Cookie) {
	t.Helper()
	id, err := f.accounts.Add(t.Context(), login, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	f.d.Exec(`UPDATE account SET role='member', models=? WHERE id=?`, oldSwitch, id)
	res, _ := f.d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Member","targetRoles":["Backend Engineer"]}')`, id)
	profile, _ := res.LastInsertId()
	f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (?, ?, 'shortlist', '', '2026-01-01T00:00:00Z')`, profile, f.vacancy)
	token, _, err := f.accounts.SignIn(t.Context(), login, testPassword, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return id, &http.Cookie{Name: sessionCookie, Value: token}
}

func (f modelsFix) choice(t *testing.T, who *http.Cookie) auth.Choice {
	t.Helper()
	text, status := callAs(t, f.base, who, "GET", "/api/account/models", nil)
	if status != 200 {
		t.Fatalf("GET /api/account/models = %d %s, want 200", status, text)
	}
	var c auth.Choice
	if err := json.Unmarshal([]byte(text), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func (f modelsFix) patch(t *testing.T, who *http.Cookie, body map[string]any) (string, int) {
	t.Helper()
	return callAs(t, f.base, who, "PATCH", "/api/account/models", body)
}

func (f modelsFix) save(t *testing.T, who *http.Cookie, body map[string]any) {
	t.Helper()
	if text, status := f.patch(t, who, body); status != 200 {
		t.Fatalf("PATCH /api/account/models %v = %d %s, want 200", body, status, text)
	}
}

type stored struct {
	Provider, ModelCheck, ModelAnswers string
	AllowPaidBulk                      bool
	DailyLimit                         int
}

func five(c auth.Choice) stored {
	return stored{c.Provider, c.ModelCheck, c.ModelAnswers, c.AllowPaidBulk, c.DailyLimit}
}

func TestAccountModels1AdministratorAndMemberSaveIndependentChoices(t *testing.T) {
	f := newModelsFix(t)
	_, member := f.member(t, "grace", 1)
	forAdmin := map[string]any{"provider": "anthropic", "modelCheck": "claude-haiku-5-5", "modelAnswers": "claude-sonnet-5-5", "allowPaidBulk": true, "dailyLimit": 40}
	forMember := map[string]any{"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o", "allowPaidBulk": false, "dailyLimit": 10}
	wantAdmin := stored{Provider: "anthropic", ModelCheck: "claude-haiku-5-5", ModelAnswers: "claude-sonnet-5-5", AllowPaidBulk: true, DailyLimit: 40}
	wantMember := stored{Provider: "openai", ModelCheck: "gpt-4o-mini", ModelAnswers: "gpt-4o", DailyLimit: 10}
	f.save(t, f.admin, forAdmin)
	f.save(t, member, forMember)
	if got := five(f.choice(t, f.admin)); got != wantAdmin {
		t.Errorf("the administrator reads %+v, want %+v", got, wantAdmin)
	}
	if got := five(f.choice(t, member)); got != wantMember {
		t.Errorf("the member reads %+v, want %+v", got, wantMember)
	}
	f.save(t, member, map[string]any{"provider": "anthropic", "modelCheck": "claude-sonnet-5-5", "allowPaidBulk": true, "dailyLimit": 3})
	if got := five(f.choice(t, f.admin)); got != wantAdmin {
		t.Errorf("after the member's change the administrator reads %+v, want %+v", got, wantAdmin)
	}
	f.save(t, f.admin, map[string]any{"provider": "openai", "dailyLimit": 99, "allowPaidBulk": false})
	if got := five(f.choice(t, member)); got != (stored{Provider: "anthropic", ModelCheck: "claude-sonnet-5-5", AllowPaidBulk: true, DailyLimit: 3}) {
		t.Errorf("after the administrator's change the member reads %+v, want its own choice", got)
	}
}

func TestAccountModels2InvalidProviderRefusedAndPartialUpdateKeeps(t *testing.T) {
	f := newModelsFix(t)
	_, member := f.member(t, "grace", 1)
	saved := stored{Provider: "anthropic", ModelCheck: "claude-haiku-5-5", ModelAnswers: "claude-sonnet-5-5", AllowPaidBulk: true, DailyLimit: 20}
	f.save(t, member, map[string]any{"provider": "anthropic", "modelCheck": "claude-haiku-5-5", "modelAnswers": "claude-sonnet-5-5", "allowPaidBulk": true, "dailyLimit": 20})
	refused := func(body map[string]any, mentions ...string) {
		t.Helper()
		text, status := f.patch(t, member, body)
		if status/100 != 4 {
			t.Errorf("PATCH %v = %d %s, want a refusal", body, status, text)
		}
		for _, word := range mentions {
			if !strings.Contains(text, word) {
				t.Errorf("PATCH %v answered %s, want it to name %q", body, text, word)
			}
		}
		if got := five(f.choice(t, member)); got != saved {
			t.Errorf("after the refused PATCH %v the choice is %+v, want %+v", body, got, saved)
		}
	}
	refused(map[string]any{"provider": "google"}, "openai", "anthropic")
	refused(map[string]any{"modelCheck": "gpt-4o"}, "model")
	refused(map[string]any{"provider": "openai", "modelAnswers": "claude-sonnet-5-5"}, "model")
	refused(map[string]any{"dailyLimit": -1})

	f.save(t, member, map[string]any{"dailyLimit": 7})
	saved.DailyLimit = 7
	if got := five(f.choice(t, member)); got != saved {
		t.Errorf("after a PATCH of the daily limit alone the choice is %+v, want %+v", got, saved)
	}
	f.save(t, member, map[string]any{"provider": "openai"})
	saved.Provider, saved.ModelCheck, saved.ModelAnswers = "openai", "", ""
	if got := five(f.choice(t, member)); got != saved {
		t.Errorf("after a PATCH of the provider alone the choice is %+v, want the models cleared", got)
	}
	f.save(t, member, map[string]any{"provider": ""})
	saved.Provider = ""
	refused(map[string]any{"modelCheck": "gpt-4o"}, "model")
}

func TestAccountModels3UnexpectedKeyNeverStored(t *testing.T) {
	f := newModelsFix(t)
	_, member := f.member(t, "grace", 1)
	const marker = "sk-invented-marker-91827364"
	if text, status := f.patch(t, member, map[string]any{"dailyLimit": 5, "apiKey": marker}); status != 200 {
		t.Fatalf("PATCH with an unexpected key = %d %s, want 200", status, text)
	}
	if got := f.choice(t, member).DailyLimit; got != 5 {
		t.Errorf("the daily limit = %d, want 5", got)
	}
	tables, err := f.d.Query(`SELECT name FROM sqlite_master WHERE type='table'`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for tables.Next() {
		var name string
		tables.Scan(&name)
		names = append(names, name)
	}
	tables.Close()
	for _, name := range names {
		rows, err := f.d.Query(`SELECT * FROM "` + name + `"`)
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
			for _, v := range vals {
				if b, ok := v.([]byte); ok {
					v = string(b)
				}
				if strings.Contains(fmt.Sprint(v), marker) {
					t.Errorf("table %s holds the key marker", name)
				}
			}
		}
		rows.Close()
	}
}

func TestAccountModels4PersonalWorkWithoutKeyNeverUsesInstanceProvider(t *testing.T) {
	f := newModelsFix(t)
	f.site.answer(200, ashbyForm)
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	id, grace := f.member(t, "grace", 1)
	var profile int64
	f.d.QueryRow(`SELECT id FROM profile WHERE account=?`, id).Scan(&profile)
	res, _ := f.d.Exec(`INSERT INTO document (account, name, kind, state, cv, text, created_at) VALUES (?, 'cv.txt', 'text', 'ready', 1, 'Go', 'then')`, id)
	doc, _ := res.LastInsertId()
	f.d.Exec(`INSERT INTO said (account, text, original, state, created_at) VALUES (?, 'I speak German', '', 'kept', 'then')`, id)
	jobs := func(kind string) int {
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind=?`, kind).Scan(&n)
		return n
	}
	page := fmt.Sprintf("/api/vacancies/%d", f.vacancy)
	refusal := func(what, text string, status int) {
		t.Helper()
		if status != 403 || !strings.Contains(text, models.NoKeyText) {
			t.Errorf("%s without a key = %d %s, want 403 with %q", what, status, text, models.NoKeyText)
		}
	}
	text, status := callAs(t, f.base, grace, "POST", page+"/application/questions", []map[string]any{{"label": "Why us?", "required": true, "options": []string{}}})
	refusal("drafting", text, status)
	text, status = callAs(t, f.base, grace, "POST", page+"/shortlist-check/retry", map[string]any{"profile": profile})
	refusal("a Shortlist check", text, status)
	text, status = callAs(t, f.base, grace, "POST", fmt.Sprintf("/api/documents/%d/analyze", doc), nil)
	refusal("reading a document", text, status)
	text, status = callAs(t, f.base, grace, "POST", "/api/facts/classify", nil)
	refusal("the topics of facts", text, status)

	f.d.Exec(`INSERT INTO application_form (account, vacancy, url, system, state, read_at) VALUES (?, ?, 'https://example.com/apply', 'page', 'read', 'then')`, id, f.vacancy)
	f.d.Exec(`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) SELECT id, 'story', 0, 'Story', 'long_text', 1, '["x"]', 'drafted' FROM application_form WHERE account=?`, id)
	text, _ = callAs(t, f.base, grace, "GET", page+"/application", nil)
	var view struct {
		Fields []struct {
			Key      string
			Revision int64
		}
	}
	json.Unmarshal([]byte(text), &view)
	if len(view.Fields) == 0 {
		t.Fatalf("the application page = %s, want the stored question", text)
	}
	text, status = callAs(t, f.base, grace, "POST", fmt.Sprintf("%s/application/fields/%s/revise", page, view.Fields[0].Key), map[string]any{"message": "shorter", "revision": view.Fields[0].Revision, "values": []string{"x"}, "asked": ""})
	refusal("a revision", text, status)

	read := insertFullVacancy(t, f.d, "https://jobs.ashbyhq.com/stackworks/6f5e4d3c-2b1a-4098-8765-4321fedcba98", "Platform Engineer", "Stackworks")
	if text, status := callAs(t, f.base, grace, "POST", fmt.Sprintf("/api/vacancies/%d/application/retry", read), nil); status != 200 {
		t.Fatalf("Retry preparation = %d %s, want 200", status, text)
	}
	var state, failure string
	waitFor(t, 10*time.Second, func() bool {
		f.d.QueryRow(`SELECT state, error FROM job WHERE kind='prepare' AND subject=?`, runner.JobSubject(id, read)).Scan(&state, &failure)
		return state != "" && state != "queued" && state != "running"
	})
	if !strings.Contains(failure, models.NoKeyText) {
		t.Errorf("the preparation ended %q %q, want %q", state, failure, models.NoKeyText)
	}

	f.r.Enqueue(runner.Spec{Kind: "recompute_fit"})
	waitFor(t, 5*time.Second, func() bool {
		_, ok := f.r.Last("recompute_fit")
		return ok && len(f.r.Active("recompute_fit")) == 0
	})
	ownModel := func(ctx context.Context, account int64) bool { return auth.HasOwnModel(ctx, f.d, account) }
	if err := queueShortlistChecks(t.Context(), time.Now().Add(3*time.Minute), f.r, f.d, f.src, ownModel); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{formread.AnswerKind, shortlistcheck.Kind, "analyze_document", "classify_facts"} {
		if n := jobs(kind); n != 0 {
			t.Errorf("%d %s jobs queued for an account without a key, want none", n, kind)
		}
	}
	if n := f.asked.calls.Load(); n != 0 {
		t.Errorf("the instance provider received %d calls for personal work, want none", n)
	}

	other, _ := f.member(t, "heidi", 1)
	var otherProfile int64
	f.d.QueryRow(`SELECT id FROM profile WHERE account=?`, other).Scan(&otherProfile)
	var queued []string
	err := inbox.QueueDueChecks(t.Context(), f.d, func(_ context.Context, account int64) bool { return account == other }, func(kind, subject string) (int64, error) {
		queued = append(queued, subject)
		return int64(len(queued)), nil
	})
	if err != nil || len(queued) != 1 || queued[0] != shortlistcheck.Subject(otherProfile, f.vacancy) {
		t.Errorf("checks queued for another account's due check = %v %v, want only %s", queued, err, shortlistcheck.Subject(otherProfile, f.vacancy))
	}
}

func TestAccountModels5SharedCompanyReadingUsesInstanceProvider(t *testing.T) {
	f := newReadFix(t, true)
	f.add(t, "Stackworks", "We build logistics software.", time.Now())
	f.queue()
	f.start(t)
	waitFor(t, 10*time.Second, func() bool { return len(f.fm.Calls()) > 0 })
}

func TestAccountModels6UpgradeKeepsOldSwitchValues(t *testing.T) {
	f := newModelsFix(t)
	off, offCookie := f.member(t, "grace", 0)
	on, onCookie := f.member(t, "heidi", 1)
	f.d.Exec(`UPDATE account SET models=0 WHERE role='administrator'`)
	switches := func() string {
		rows, err := f.d.Query(`SELECT id, models FROM account ORDER BY id`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out strings.Builder
		for rows.Next() {
			var id, v int
			rows.Scan(&id, &v)
			fmt.Fprintf(&out, "%d=%d ", id, v)
		}
		return out.String()
	}
	before := switches()
	if !strings.Contains(before, strconv.FormatInt(off, 10)+"=0") || !strings.Contains(before, strconv.FormatInt(on, 10)+"=1") {
		t.Fatalf("the old switches = %q, want different stored values", before)
	}
	for _, who := range []*http.Cookie{f.admin, offCookie, onCookie} {
		text, _ := callAs(t, f.base, who, "GET", "/api/account/models", nil)
		f.patch(t, who, map[string]any{"dailyLimit": 3, "models": true})
		patched, _ := f.patch(t, who, map[string]any{"models": false})
		if oldSwitch.MatchString(text + patched) {
			t.Errorf("the model choice routes answered %s %s, want no old switch", text, patched)
		}
	}
	list, _ := callAs(t, f.base, f.admin, "GET", "/api/admin/accounts", nil)
	if oldSwitch.MatchString(list) {
		t.Errorf("the Accounts route answered %s, want no old switch", list)
	}
	callAs(t, f.base, f.admin, "PATCH", fmt.Sprintf("/api/admin/accounts/%d", off), map[string]any{"models": true})
	callAs(t, f.base, f.admin, "PATCH", fmt.Sprintf("/api/admin/accounts/%d", on), map[string]any{"models": false})
	if after := switches(); after != before {
		t.Errorf("the old switches after the routes = %q, want %q", after, before)
	}
	f.d.Exec(`INSERT INTO said (account, text, original, state, created_at) VALUES (?, 'I speak German', '', 'kept', 'then')`, off)
	f.d.Exec(`INSERT INTO said (account, text, original, state, created_at) VALUES (?, 'I speak German', '', 'kept', 'then')`, on)
	for name, who := range map[string]*http.Cookie{"0": offCookie, "1": onCookie} {
		if text, status := callAs(t, f.base, who, "POST", "/api/facts/classify", nil); status != 403 || !strings.Contains(text, models.NoKeyText) {
			t.Errorf("a member with the old switch at %s sorting facts = %d %s, want 403 with %q", name, status, text, models.NoKeyText)
		}
	}
}

func TestAccountModels7TodayCallsCountOnlyThisAccountsBackgroundCalls(t *testing.T) {
	f := newModelsFix(t)
	first, firstCookie := f.member(t, "grace", 1)
	second, secondCookie := f.member(t, "heidi", 1)
	now := time.Now().UTC()
	yesterday := now.Add(-48 * time.Hour)
	add := func(account int64, at time.Time, background int, n int) {
		for range n {
			if _, err := f.d.Exec(`INSERT INTO model_call (created_at, kind, background, provider, model, chars_in, tokens_in, chars_out, tokens_out, duration_ms, outcome, account) VALUES (?, 'shortlist_check', ?, 'p', 'm', 0, 0, 0, 0, 0, 'ok', ?)`, at.Format(time.RFC3339), background, account); err != nil {
				t.Fatal(err)
			}
		}
	}
	add(first, now, 1, 3)
	add(first, now, 0, 2)
	add(first, yesterday, 1, 4)
	add(second, now, 1, 1)
	add(second, yesterday, 1, 5)
	add(0, now, 1, 6)
	if got := f.choice(t, firstCookie).TodayCalls; got != 3 {
		t.Errorf("the first account's todayCalls = %d, want 3", got)
	}
	if got := f.choice(t, secondCookie).TodayCalls; got != 1 {
		t.Errorf("the second account's todayCalls = %d, want 1", got)
	}
}
