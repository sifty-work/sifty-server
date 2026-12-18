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
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

const noKeySentence = "Add your key in Settings › Models."

type keylessSource struct {
	readySource
	gate *models.Gate
}

func (s keylessSource) ForAccount(kind, class string, account int64, vacancy ...int64) models.Model {
	return s.gate.ForAccount(kind, class, account, vacancy...)
}

type frozenClock struct {
	mu     sync.Mutex
	frozen *time.Time
	manual bool
	timers []manualTimer
}

type manualTimer struct {
	at time.Time
	ch chan time.Time
}

func (c *frozenClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.frozen != nil {
		return *c.frozen
	}
	return time.Now()
}

func (c *frozenClock) freeze(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frozen = &t
}

func (c *frozenClock) holdTimers(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.frozen, c.manual = &t, true
}

func (c *frozenClock) after(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.manual {
		return time.After(d)
	}
	ch := make(chan time.Time, 1)
	if d <= 0 {
		ch <- *c.frozen
		return ch
	}
	c.timers = append(c.timers, manualTimer{c.frozen.Add(d), ch})
	return ch
}

func (c *frozenClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := c.frozen.Add(d)
	c.frozen = &t
	kept := c.timers[:0]
	for _, timer := range c.timers {
		if timer.at.After(t) {
			kept = append(kept, timer)
			continue
		}
		timer.ch <- t
	}
	c.timers = kept
}

func (c *frozenClock) pending() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.timers)
}

type modelsFix struct {
	formFix
	accounts *auth.Store
	admin    *http.Cookie
	src      modelSource
	gate     *models.Gate
	clock    *frozenClock
}

func newModelsFix(t *testing.T) modelsFix {
	t.Helper()
	d := openTestDB(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	r := runner.New(d, nil, time.Now, logger)
	site := &formSite{prefix: "https://jobs.ashbyhq.com/api/non-user-graphql", status: 200}
	ready := &atomic.Bool{}
	ready.Store(true)
	settings := filepath.Join(t.TempDir(), "sifty.yaml")
	if err := os.WriteFile(settings, []byte("providers:\n  box: {type: openai, model: m, cost: local, endpoint: \"http://127.0.0.1:1\"}\nwork: {shortlist_check: box}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	clock := &frozenClock{}
	var gate *models.Gate
	src := registerKindsOn(t, r, d, func(d *db.DB, store *config.Store) modelSource {
		gate = newGate(d, store, false, nil, logger, clock.now, clock.after)
		return keylessSource{readySource{fixedModel{noDrafts{}}, ready}, gate}
	}, settings, newCatalog(d, time.Now), time.Now, site)
	accounts := addHarnessAccount(t, d)
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := server.New(server.Options{
		Version: "test", Port: l.Addr().(*net.TCPAddr).Port, Logger: logger, BinaryUploadPaths: []string{"/api/documents"}, Session: auth.HasSession(accounts),
	}, func(mux *http.ServeMux) {
		registerAllRoutes(mux, logger, gate, d, clock.now, nil, nil, nil, func() {}, t.TempDir(), candidate.Readers{}, collect.New(nil, nil, nil, nil, nil, false, nil, logger), r, nil, t.TempDir(), nil, nil, src, nil, accounts, "", nil, features.New(d, nil), ownModelOf(d), locate.Finder{Boards: boardLists{}})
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
	return modelsFix{f, accounts, cookieOf(ts.URL), src, gate, clock}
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
	return id, &http.Cookie{Name: auth.SessionCookie, Value: token}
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

func TestAccountModelsRefuseAnUnknownProvider(t *testing.T) {
	f := newModelsFix(t)
	_, member := f.member(t, "grace")
	for name, who := range map[string]*http.Cookie{"a member": member, "the administrator": f.admin} {
		saved := map[string]any{"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o", "allowPaidBulk": true, "dailyLimit": 12}
		want := stored{Provider: "openai", ModelCheck: "gpt-4o-mini", ModelAnswers: "gpt-4o", AllowPaidBulk: true, DailyLimit: 12}
		f.save(t, who, saved)
		text, status := f.patch(t, who, map[string]any{"provider": "google", "allowPaidBulk": false, "dailyLimit": 99})
		if status != 422 {
			t.Errorf("%s: PATCH with provider google = %d %s, want 422", name, status, text)
		}
		var answer struct{ Error string }
		json.Unmarshal([]byte(text), &answer)
		if answer.Error == "" || !strings.HasSuffix(answer.Error, ".") {
			t.Errorf("%s: PATCH with provider google answered %s, want a sentence ending with a period", name, text)
		}
		if got := five(f.choice(t, who)); got != want {
			t.Errorf("%s: after the refused PATCH the account reads %+v, want %+v as saved", name, got, want)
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

const ashbyDataURL = "https://jobs.ashbyhq.com/api/non-user-graphql?op=ApiJobPosting&variables=%7B%22organizationHostedJobsPageName%22%3A%22{org}%22%2C%22jobPostingId%22%3A%22{id}%22%7D&query=query%20ApiJobPosting%28%24organizationHostedJobsPageName%3A%20String%21%2C%20%24jobPostingId%3A%20String%21%29%20%7B%20jobPosting%28organizationHostedJobsPageName%3A%20%24organizationHostedJobsPageName%2C%20jobPostingId%3A%20%24jobPostingId%29%20%7B%20descriptionHtml%20applicationForm%20%7B%20sections%20%7B%20fieldEntries%20%7B%20id%20field%20isRequired%20isHidden%20%7D%20%7D%20%7D%20%7D%20%7D"

func TestOwnModelWorkNeverRunsOnInstanceProvider(t *testing.T) {
	var asked atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"choices":[{"message":{"content":"{\"answers\":[],\"domains\":[]}"}}]}`)
	}))
	t.Cleanup(provider.Close)

	const preparedID = "6f5e4d3c-2b1a-4098-8765-4321fedcba98"
	replay := t.TempDir()
	form := filepath.Join(replay, "form.json")
	if err := os.WriteFile(form, []byte(ashbyForm), 0600); err != nil {
		t.Fatal(err)
	}
	index, _ := json.Marshal(map[string]any{"entries": []map[string]any{{
		"url": strings.NewReplacer("{org}", "northwind", "{id}", preparedID).Replace(ashbyDataURL), "status": 200, "content_type": "application/json", "body_file": "form.json",
	}}})
	if err := os.WriteFile(filepath.Join(replay, "index.json"), index, 0600); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	cfg := fmt.Sprintf("providers:\n  box: {type: openai, model: m, cost: local, endpoint: %q}\nwork: {reading: box, shortlist_check: box, preparation: box, rewriting: box, facts: box}\n", provider.URL)
	if err := os.WriteFile(filepath.Join(dir, "sifty.yaml"), []byte(cfg), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open seed db: %v", err)
	}
	addHarnessAccount(t, d)
	insertProfile(t, d, 1, "Backend Engineer")
	own := insertFullVacancy(t, d, "https://example.com/jobs/own", "Backend Engineer", "Stackworks")
	prepared := insertFullVacancy(t, d, "https://jobs.ashbyhq.com/northwind/"+preparedID, "Platform Engineer", "Northwind")
	unread := insertFullVacancy(t, d, "https://example.com/jobs/unread", "Data Engineer", "Fernhill Labs")
	seedFacts(t, d, own, "own", "Fluent German")
	decideAll := func(profile int64) {
		for _, v := range []int64{own, prepared, unread} {
			if _, err := d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (?, ?, 'shortlist', '', '2026-01-01T00:00:00Z')`, profile, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	decideAll(1)
	d.Close()

	port, cancel := startServer(t, dir, false, "--replay", replay)
	t.Cleanup(cancel)
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	admin := cookieOf(base)
	if err := runAccount(t, dir, testPassword+"\n"+testPassword+"\n", "add", "grace"); err != nil {
		t.Fatalf("account add: %v", err)
	}
	d, err = db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open the data folder: %v", err)
	}
	defer d.Close()
	var member int64
	d.QueryRow(`SELECT id FROM account WHERE login='grace'`).Scan(&member)
	d.Exec(`UPDATE account SET role='member' WHERE id=?`, member)
	res, _ := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Member","targetRoles":["Backend Engineer"]}')`, member)
	memberProfile, _ := res.LastInsertId()
	decideAll(memberProfile)
	_, signedIn := sessionCall(t, "POST", base, signInReq{Login: "grace", Password: testPassword}, nil)
	memberCookie := signedIn.Cookies()[0]

	waitFor(t, 10*time.Second, func() bool {
		var n int
		d.QueryRow(`SELECT count(*) FROM job WHERE state IN ('queued','running')`).Scan(&n)
		return n == 0
	})
	seedFacts(t, d, own, "own", "Fluent German")
	before := asked.Load()

	page := fmt.Sprintf("/api/vacancies/%d", own)
	refusal := func(who, what, text string, status int) {
		t.Helper()
		if status != 403 || !strings.Contains(text, noKeySentence) {
			t.Errorf("%s: %s without a key = %d %s, want 403 with %q", who, what, status, text, noKeySentence)
		}
	}
	for who, account := range map[string]struct {
		id     int64
		cookie *http.Cookie
	}{"a member": {member, memberCookie}, "the administrator": {1, admin}} {
		var profile int64
		d.QueryRow(`SELECT id FROM profile WHERE account=? ORDER BY id LIMIT 1`, account.id).Scan(&profile)
		res, _ := d.Exec(`INSERT INTO document (account, name, kind, state, cv, text, created_at) VALUES (?, 'cv.txt', 'text', 'ready', 1, 'Go', 'then')`, account.id)
		doc, _ := res.LastInsertId()
		d.Exec(`INSERT INTO said (account, text, original, state, created_at) VALUES (?, 'I speak German', '', 'kept', 'then')`, account.id)
		d.Exec(`INSERT INTO application_form (account, vacancy, url, system, state, read_at) VALUES (?, ?, 'https://example.com/apply', 'page', 'read', 'then') ON CONFLICT (account, vacancy) DO UPDATE SET url=excluded.url, system=excluded.system, state=excluded.state, reason='', read_at=excluded.read_at`, account.id, own)
		d.Exec(`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) SELECT id, 'story', 0, 'Story', 'long_text', 1, '["x"]', 'drafted' FROM application_form WHERE account=? AND vacancy=?`, account.id, own)
		d.Exec(`INSERT INTO application_field (form, key, position, label, kind, required, answer, source) SELECT id, 'motivation', 1, 'What draws you to this role?', 'long_text', 1, '[]', '' FROM application_form WHERE account=? AND vacancy=?`, account.id, own)

		left := map[string]string{
			"shortlist_check":   shortlistcheck.Subject(profile, own),
			"analyze_document":  strconv.FormatInt(doc, 10),
			"classify_facts":    strconv.FormatInt(account.id, 10),
			formread.AnswerKind: runner.JobSubject(account.id, own),
		}
		for kind, subject := range left {
			if _, err := d.Exec(`INSERT INTO job (kind, subject, priority, state, attempts, not_before, progress, error, params, created, updated) VALUES (?, ?, 0, 'queued', 0, '2000-01-01T00:00:00Z', '{}', '', NULL, '2000-01-01T00:00:00Z', '2000-01-01T00:00:00Z')`, kind, subject); err != nil {
				t.Fatalf("%s: queueing a job left from before: %v", who, err)
			}
		}
		for kind, subject := range left {
			var state, failure string
			waitFor(t, 10*time.Second, func() bool {
				d.QueryRow(`SELECT state, error FROM job WHERE kind=? AND subject=?`, kind, subject).Scan(&state, &failure)
				return state != "" && state != "queued" && state != "running"
			})
			if state != "failed" || !strings.Contains(failure, noKeySentence) {
				t.Errorf("%s: the job of kind %s left in the queue ended %q %q, want failed with %q", who, kind, state, failure, noKeySentence)
			}
		}

		text, status := callAs(t, base, account.cookie, "POST", page+"/application/questions", []map[string]any{{"label": "Why us?", "required": true, "options": []string{}}})
		refusal(who, "drafting", text, status)
		text, status = callAs(t, base, account.cookie, "POST", page+"/shortlist-check/retry", map[string]any{"profile": profile})
		refusal(who, "a Shortlist check", text, status)
		text, status = callAs(t, base, account.cookie, "POST", fmt.Sprintf("/api/documents/%d/analyze", doc), nil)
		refusal(who, "reading a document", text, status)
		text, status = callAs(t, base, account.cookie, "POST", "/api/facts/classify", nil)
		refusal(who, "the topics of facts", text, status)

		type storedField struct {
			Key      string
			Values   []string
			Revision int64
			Versions any
		}
		readFields := func() []storedField {
			text, _ := callAs(t, base, account.cookie, "GET", page+"/application", nil)
			var view struct{ Fields []storedField }
			json.Unmarshal([]byte(text), &view)
			if len(view.Fields) == 0 {
				t.Fatalf("%s: the application page = %s, want the stored question", who, text)
			}
			return view.Fields
		}
		fieldsBefore := readFields()
		text, status = callAs(t, base, account.cookie, "POST", fmt.Sprintf("%s/application/fields/%s/revise", page, fieldsBefore[0].Key), map[string]any{"message": "shorter", "revision": fieldsBefore[0].Revision, "values": []string{"x"}, "asked": ""})
		refusal(who, "a revision", text, status)
		if fieldsAfter := readFields(); fmt.Sprintf("%+v", fieldsAfter) != fmt.Sprintf("%+v", fieldsBefore) {
			t.Errorf("%s: after a refused revision the fields read %+v, want %+v as before", who, fieldsAfter, fieldsBefore)
		}

		if text, status := callAs(t, base, account.cookie, "POST", fmt.Sprintf("/api/vacancies/%d/application/retry", prepared), nil); status != 200 {
			t.Fatalf("%s: Retry preparation = %d %s, want 200", who, status, text)
		}
		var state, failure string
		waitFor(t, 10*time.Second, func() bool {
			d.QueryRow(`SELECT state, error FROM job WHERE kind='prepare' AND subject=?`, runner.JobSubject(account.id, prepared)).Scan(&state, &failure)
			return state != "" && state != "queued" && state != "running"
		})
		if !strings.Contains(failure, noKeySentence) {
			t.Errorf("%s: the preparation ended %q %q, want %q", who, state, failure, noKeySentence)
		}
	}
	if n := asked.Load() - before; n != 0 {
		t.Fatalf("the instance provider received %d requests for own work, want none", n)
	}

	if text, status := callAs(t, base, admin, "GET", fmt.Sprintf("/api/vacancies/%d", unread), nil); status != 200 {
		t.Fatalf("opening a vacancy = %d %s, want 200", status, text)
	}
	waitFor(t, 10*time.Second, func() bool { return asked.Load() > before })
}

func TestShortlistTickQueuesNothingWithoutKey(t *testing.T) {
	f := newModelsFix(t)
	seedFacts(t, f.d, f.vacancy, "2026-01-01T00:00:00Z", "Fluent German")
	member, memberCookie := f.member(t, "grace")
	f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, reason, decided_at) VALUES (1, ?, 'shortlist', '', '2026-01-01T00:00:00Z')`, f.vacancy)
	for _, who := range []*http.Cookie{memberCookie, f.admin} {
		f.save(t, who, map[string]any{"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o"})
	}
	f.r.Enqueue(runner.Spec{Kind: "recompute_fit"})
	waitFor(t, 5*time.Second, func() bool {
		_, ok := f.r.Last("recompute_fit")
		return ok && len(f.r.Active("recompute_fit")) == 0
	})
	if err := f.gate.Ready(models.NamedTask("shortlist_check").Work); err != nil {
		t.Fatalf("the Shortlist check has no provider, so the tick would stop before any account: %v", err)
	}
	accounts := map[string]int64{"a member": member, "the administrator": 1}
	queued := func(account int64) int {
		var profile int64
		f.d.QueryRow(`SELECT id FROM profile WHERE account=? ORDER BY id LIMIT 1`, account).Scan(&profile)
		var n int
		f.d.QueryRow(`SELECT count(*) FROM job WHERE kind=? AND subject=?`, shortlistcheck.Kind, shortlistcheck.Subject(profile, f.vacancy)).Scan(&n)
		return n
	}
	now := time.Now().Add(3 * time.Minute)
	backgroundTick(f.r, f.d, f.gate, false, slog.New(slog.NewTextHandler(io.Discard, nil)))(now)
	for who, account := range accounts {
		if n := queued(account); n != 0 {
			t.Errorf("%s: %d Shortlist checks queued for an account with a chosen check model and no key, want none", who, n)
		}
	}
	if err := queueShortlistChecks(context.Background(), now, f.r, f.d, f.gate, func(context.Context, int64) bool { return true }); err != nil {
		t.Fatal(err)
	}
	for who, account := range accounts {
		if n := queued(account); n != 1 {
			t.Fatalf("%s: the same tick with a key queued %d Shortlist checks, want 1, so nothing but the missing key held them back", who, n)
		}
	}
}
