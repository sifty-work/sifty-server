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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/analysis"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

type countingModel struct{ calls atomic.Int32 }

func (m *countingModel) Complete(context.Context, models.Request) (models.Response, error) {
	m.calls.Add(1)
	return models.Response{Text: `{"answers":[]}`}, nil
}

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

func (f modelsFix) member(t *testing.T, login string) (int64, *http.Cookie) {
	t.Helper()
	id, err := f.accounts.Add(t.Context(), login, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	f.d.Exec(`UPDATE account SET role='member' WHERE id=?`, id)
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

func TestAccountModelsChangeLeavesOtherAccountsAsTheyWere(t *testing.T) {
	f := newModelsFix(t)
	_, member := f.member(t, "grace")
	before := map[string]any{"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o", "allowPaidBulk": false, "dailyLimit": 10}
	wantBefore := stored{Provider: "openai", ModelCheck: "gpt-4o-mini", ModelAnswers: "gpt-4o", DailyLimit: 10}
	change := map[string]any{"provider": "anthropic", "modelCheck": "claude-haiku-5-5", "modelAnswers": "claude-sonnet-5-5", "allowPaidBulk": true, "dailyLimit": 40}
	wantChange := stored{Provider: "anthropic", ModelCheck: "claude-haiku-5-5", ModelAnswers: "claude-sonnet-5-5", AllowPaidBulk: true, DailyLimit: 40}
	for name, who := range map[string]struct{ changing, other *http.Cookie }{
		"a member changes and the administrator keeps its own": {member, f.admin},
		"the administrator changes and a member keeps its own": {f.admin, member},
	} {
		f.save(t, who.changing, before)
		f.save(t, who.other, before)
		f.save(t, who.changing, change)
		if got := five(f.choice(t, who.changing)); got != wantChange {
			t.Errorf("%s: the changing account reads %+v, want %+v", name, got, wantChange)
		}
		if got := five(f.choice(t, who.other)); got != wantBefore {
			t.Errorf("%s: the other account reads %+v, want %+v", name, got, wantBefore)
		}
	}
}

func TestAccountModelsPatchStoresNoKey(t *testing.T) {
	f := newModelsFix(t)
	_, member := f.member(t, "grace")
	const marker = "sk-invented-marker-91827364"
	text, status := f.patch(t, member, map[string]any{"dailyLimit": 5, "apiKey": marker})
	if status != 200 {
		t.Fatalf("PATCH with a key field = %d %s, want 200", status, text)
	}
	if strings.Contains(text, marker) {
		t.Errorf("the PATCH answered %s, want no key", text)
	}
	later, _ := callAs(t, f.base, member, "GET", "/api/account/models", nil)
	if strings.Contains(later, marker) {
		t.Errorf("a later GET answered %s, want no key", later)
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

func TestOwnModelWorkNeverRunsOnInstanceProvider(t *testing.T) {
	f := newModelsFix(t)
	f.site.answer(200, ashbyForm)
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	var admin int64
	f.d.QueryRow(`SELECT id FROM account WHERE role='administrator'`).Scan(&admin)
	f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) SELECT id, ?, 'shortlist', '', '2026-01-01T00:00:00Z' FROM profile WHERE account=?`, f.vacancy, admin)
	member, memberCookie := f.member(t, "grace")
	read := insertFullVacancy(t, f.d, "https://jobs.ashbyhq.com/stackworks/6f5e4d3c-2b1a-4098-8765-4321fedcba98", "Platform Engineer", "Stackworks")
	page := fmt.Sprintf("/api/vacancies/%d", f.vacancy)
	refusal := func(who, what, text string, status int) {
		t.Helper()
		if status != 403 || !strings.Contains(text, models.NoKeyText) {
			t.Errorf("%s: %s without a key = %d %s, want 403 with %q", who, what, status, text, models.NoKeyText)
		}
	}
	for who, account := range map[string]struct {
		id     int64
		cookie *http.Cookie
	}{"a member": {member, memberCookie}, "the administrator": {admin, f.admin}} {
		var profile int64
		f.d.QueryRow(`SELECT id FROM profile WHERE account=? ORDER BY id LIMIT 1`, account.id).Scan(&profile)
		res, _ := f.d.Exec(`INSERT INTO document (account, name, kind, state, cv, text, created_at) VALUES (?, 'cv.txt', 'text', 'ready', 1, 'Go', 'then')`, account.id)
		doc, _ := res.LastInsertId()
		f.d.Exec(`INSERT INTO said (account, text, original, state, created_at) VALUES (?, 'I speak German', '', 'kept', 'then')`, account.id)
		f.d.Exec(`INSERT INTO application_form (account, vacancy, url, system, state, read_at) VALUES (?, ?, 'https://example.com/apply', 'page', 'read', 'then')`, account.id, f.vacancy)
		f.d.Exec(`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) SELECT id, 'story', 0, 'Story', 'long_text', 1, '["x"]', 'drafted' FROM application_form WHERE account=?`, account.id)

		text, status := callAs(t, f.base, account.cookie, "POST", page+"/application/questions", []map[string]any{{"label": "Why us?", "required": true, "options": []string{}}})
		refusal(who, "drafting", text, status)
		text, status = callAs(t, f.base, account.cookie, "POST", page+"/shortlist-check/retry", map[string]any{"profile": profile})
		refusal(who, "a Shortlist check", text, status)
		text, status = callAs(t, f.base, account.cookie, "POST", fmt.Sprintf("/api/documents/%d/analyze", doc), nil)
		refusal(who, "reading a document", text, status)
		text, status = callAs(t, f.base, account.cookie, "POST", "/api/facts/classify", nil)
		refusal(who, "the topics of facts", text, status)

		text, _ = callAs(t, f.base, account.cookie, "GET", page+"/application", nil)
		var view struct {
			Fields []struct {
				Key      string
				Revision int64
			}
		}
		json.Unmarshal([]byte(text), &view)
		if len(view.Fields) == 0 {
			t.Fatalf("%s: the application page = %s, want the stored question", who, text)
		}
		text, status = callAs(t, f.base, account.cookie, "POST", fmt.Sprintf("%s/application/fields/%s/revise", page, view.Fields[0].Key), map[string]any{"message": "shorter", "revision": view.Fields[0].Revision, "values": []string{"x"}, "asked": ""})
		refusal(who, "a revision", text, status)

		if text, status := callAs(t, f.base, account.cookie, "POST", fmt.Sprintf("/api/vacancies/%d/application/retry", read), nil); status != 200 {
			t.Fatalf("%s: Retry preparation = %d %s, want 200", who, status, text)
		}
		var state, failure string
		waitFor(t, 10*time.Second, func() bool {
			f.d.QueryRow(`SELECT state, error FROM job WHERE kind='prepare' AND subject=?`, runner.JobSubject(account.id, read)).Scan(&state, &failure)
			return state != "" && state != "queued" && state != "running"
		})
		if !strings.Contains(failure, models.NoKeyText) {
			t.Errorf("%s: the preparation ended %q %q, want %q", who, state, failure, models.NoKeyText)
		}
	}
	if n := f.asked.calls.Load(); n != 0 {
		t.Fatalf("the instance provider received %d calls for own work, want none", n)
	}

	subject, needed, err := analysis.ReadSubjectOf(t.Context(), f.d, f.vacancy)
	if err != nil || !needed {
		t.Fatalf("the company's reading subject = %q %v %v, want one that needs reading", subject, needed, err)
	}
	f.r.Enqueue(runner.Spec{Kind: analysis.ReadKind, Subject: subject, Priority: analysis.OpenedPriority})
	waitFor(t, 10*time.Second, func() bool { return f.asked.calls.Load() > 0 })
	if f.asked.calls.Load() == 0 {
		t.Errorf("reading companies did not reach the instance provider")
	}
}

func TestShortlistTickQueuesNothingWithoutKey(t *testing.T) {
	f := newModelsFix(t)
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	first, _ := f.member(t, "grace")
	second, _ := f.member(t, "heidi")
	profileOf := func(account int64) int64 {
		var id int64
		f.d.QueryRow(`SELECT id FROM profile WHERE account=?`, account).Scan(&id)
		return id
	}
	f.r.Enqueue(runner.Spec{Kind: "recompute_fit"})
	waitFor(t, 5*time.Second, func() bool {
		_, ok := f.r.Last("recompute_fit")
		return ok && len(f.r.Active("recompute_fit")) == 0
	})
	hasKey := func(_ context.Context, account int64) bool { return account == second }
	if err := queueShortlistChecks(t.Context(), time.Now().Add(3*time.Minute), f.r, f.d, f.src, hasKey); err != nil {
		t.Fatal(err)
	}
	queued := func(account int64) int {
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind=? AND subject=?`, shortlistcheck.Kind, shortlistcheck.Subject(profileOf(account), f.vacancy)).Scan(&n)
		return n
	}
	if n := queued(first); n != 0 {
		t.Errorf("%d Shortlist checks queued for the account without a key, want none", n)
	}
	if n := queued(second); n != 1 {
		t.Errorf("%d Shortlist checks queued for the account with a key, want 1", n)
	}
}
