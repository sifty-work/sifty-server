package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/websearch"
)

func newRelayServer(t *testing.T) (base string, d *db.DB, addSignedIn func(login string) (*http.Cookie, int64)) {
	t.Helper()
	d = openTestDB(t)
	p := filepath.Join(t.TempDir(), "sifty.yaml")
	store, _, err := config.Open(p)
	if err != nil {
		t.Fatalf("open settings: %v", err)
	}
	broker := newRelayBroker(time.Now)
	gate := models.NewGate(d, store, false, nil, nil)
	gate.SetBroker(broker, accountChoice(d))
	t.Cleanup(func() { gate.Stop(context.Background()) })
	r := runner.New(d, map[string]int{"cpu": 1}, time.Now, slog.New(slog.NewTextHandler(io.Discard, nil)))
	registerKindsOn(t, r, d, func(*db.DB, *config.Store) modelSource { return gate }, filepath.Join(t.TempDir(), "sifty.yaml"), catalog.New(d, time.Now), time.Now, fetchtest.NewMap())
	rCtx, rCancel := context.WithCancel(context.Background())
	t.Cleanup(rCancel)
	go r.Start(rCtx)
	accounts := addHarnessAccount(t, d)
	l, lErr := net.Listen("tcp", "127.0.0.1:0")
	if lErr != nil {
		t.Fatalf("listen: %v", lErr)
	}
	port := l.Addr().(*net.TCPAddr).Port
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{
		Version:           "test",
		Port:              port,
		Logger:            logger,
		BinaryUploadPaths: []string{"/api/documents"},
		Session:           hasSession(accounts),
	}, func(mux *http.ServeMux) {
		registerAllRoutes(mux, logger, gate, d, time.Now, nil, nil, nil,
			func() {}, t.TempDir(),
			candidate.Readers{}, collect.New(nil, nil, nil, nil, nil, false, nil, logger),
			r, nil, t.TempDir(), nil, nil, gate, nil, accounts, "", nil,
			features.New(d, nil), nil, broker)
	})
	ts := httptest.NewUnstartedServer(h)
	ts.Listener = l
	ts.Start()
	t.Cleanup(ts.Close)
	base = ts.URL
	u, _ := url.Parse(base)
	signInHarness(t, u.Host, accounts)
	addSignedIn = func(login string) (*http.Cookie, int64) {
		id, addErr := accounts.Add(context.Background(), login, testPassword)
		if addErr != nil {
			t.Fatalf("add account %s: %v", login, addErr)
		}
		d.Exec(`UPDATE account SET role='member' WHERE id=?`, id)
		token, _, signErr := accounts.SignIn(context.Background(), login, testPassword, "127.0.0.1")
		if signErr != nil {
			t.Fatalf("sign in %s: %v", login, signErr)
		}
		return &http.Cookie{Name: sessionCookie, Value: token}, id
	}
	return base, d, addSignedIn
}

func openTestDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(fmt.Sprintf("%s/test.db", t.TempDir()), db.Migrations)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	addHarnessAccount(t, d)
	return d
}

const (
	harnessPassword = "harness password"
	harnessID       = 1
)

var (
	rawTransport = http.DefaultTransport
	bare         = &http.Client{Transport: rawTransport}
	harnessKeys  sync.Map
)

type cookieTransport struct{}

func (cookieTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if c, ok := harnessKeys.Load(r.URL.Host); ok && r.Header.Get("Cookie") == "" {
		r = r.Clone(r.Context())
		r.AddCookie(c.(*http.Cookie))
	}
	return rawTransport.RoundTrip(r)
}

func init() { http.DefaultTransport = cookieTransport{} }

func addHarnessAccount(t *testing.T, d *db.DB) *auth.Store {
	t.Helper()
	accounts := auth.New(d, time.Now)
	if id, err := accounts.Add(context.Background(), "harness", harnessPassword); err == nil {
		if _, err := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Default"}')`, id); err != nil {
			t.Fatalf("add a profile: %v", err)
		}
	}
	return accounts
}

func signInHarness(t *testing.T, host string, accounts *auth.Store) {
	t.Helper()
	token, _, err := accounts.SignIn(context.Background(), "harness", harnessPassword, "127.0.0.1")
	if err != nil {
		t.Fatalf("sign the harness in: %v", err)
	}
	harnessKeys.Store(host, &http.Cookie{Name: sessionCookie, Value: token})
}

func startServer(t *testing.T, dir string, offline bool, extra ...string) (port int, cancel func()) {
	t.Helper()
	return startServerWithStderr(t, dir, offline, io.Discard, extra...)
}

func startServerWithStderr(t *testing.T, dir string, offline bool, stderr io.Writer, extra ...string) (port int, cancel func()) {
	t.Helper()
	port, cancel = startServerBare(t, dir, offline, stderr, extra...)
	database, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		cancel()
		t.Fatalf("open the data folder: %v", err)
	}
	defer database.Close()
	signInHarness(t, fmt.Sprintf("127.0.0.1:%d", port), addHarnessAccount(t, database))
	return port, cancel
}

func startServerBare(t *testing.T, dir string, offline bool, stderr io.Writer, extra ...string) (port int, cancel func()) {
	t.Helper()
	ctx, cancelCtx := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	done := make(chan struct{})
	args := []string{"serve", "--data-dir", dir, "--port", "0"}
	if offline {
		args = append(args, "--offline")
	}
	args = append(args, extra...)
	go func() {
		defer close(done)
		run(ctx, args, pw, stderr)
		pw.Close()
	}()
	sc := bufio.NewScanner(pr)
	portCh := make(chan int, 1)
	go func() {
		for sc.Scan() {
			line := sc.Text()
			if strings.HasPrefix(line, "Listening on http://127.0.0.1:") {
				var p int
				if _, err := fmt.Sscanf(line, "Listening on http://127.0.0.1:%d", &p); err == nil {
					portCh <- p
					return
				}
			}
		}
		portCh <- 0
	}()
	select {
	case p := <-portCh:
		if p == 0 {
			cancelCtx()
			t.Fatal("did not receive 'Listening on' line")
		}
		port = p
	case <-time.After(10 * time.Second):
		cancelCtx()
		t.Fatal("timeout waiting for server to start")
	}
	cancel = func() { cancelCtx(); <-done; pr.Close() }
	return port, cancel
}

type fixedModel struct{ models.Model }

func (f fixedModel) For(string, string, ...int64) models.Model { return f.Model }

func (f fixedModel) ForAccount(string, string, int64, ...int64) models.Model { return f.Model }

func (fixedModel) Ready(string) error { return errors.New("no model chosen") }

func (fixedModel) CountSearch(context.Context, string, int64) error { return nil }

func registerKindsWith(t *testing.T, r *runner.Runner, d *db.DB, m models.Model) {
	t.Helper()
	registerKindsAt(t, r, d, m, catalog.New(d, time.Now), time.Now)
}

func registerKindsAt(t *testing.T, r *runner.Runner, d *db.DB, m models.Model, cat *catalog.Catalog, now func() time.Time) {
	t.Helper()
	registerKindsFetching(t, r, d, m, cat, now, fetchtest.NewMap())
}

func registerKindsFetching(t *testing.T, r *runner.Runner, d *db.DB, m models.Model, cat *catalog.Catalog, now func() time.Time, f fetch.Fetcher) {
	t.Helper()
	registerKindsOn(t, r, d, func(*db.DB, *config.Store) modelSource { return fixedModel{m} }, filepath.Join(t.TempDir(), "sifty.yaml"), cat, now, f)
}

func registerKindsOn(t *testing.T, r *runner.Runner, d *db.DB, source func(*db.DB, *config.Store) modelSource, settings string, cat *catalog.Catalog, now func() time.Time, f fetch.Fetcher) modelSource {
	t.Helper()
	store, _, err := config.Open(settings)
	if err != nil {
		t.Fatalf("open settings: %v", err)
	}
	src := source(d, store)
	registerJobKinds(r, d, store, src, cat, f, slog.New(slog.NewTextHandler(io.Discard, nil)), false, now, formread.NewReader(f, formread.Embedded()), websearch.New(store, func(string) string { return "" }, false), t.TempDir(), t.TempDir())
	return src
}

func newRouteServer(t *testing.T, d *db.DB, r *runner.Runner) string {
	t.Helper()
	return newRouteServerWithReaders(t, d, r, candidate.Readers{PDF: candidate.ProgramText{Program: filepath.Join(t.TempDir(), "absent")}})
}

func newRouteServerWithReaders(t *testing.T, d *db.DB, r *runner.Runner, readers candidate.Readers) string {
	t.Helper()
	return newRouteServerWithReading(t, d, r, readers, nil)
}

func newRouteServerWithReading(t *testing.T, d *db.DB, r *runner.Runner, readers candidate.Readers, rd *reading) string {
	t.Helper()
	return newRouteServerOn(t, d, r, readers, rd, nil)
}

func newRouteServerOn(t *testing.T, d *db.DB, r *runner.Runner, readers candidate.Readers, rd *reading, source modelSource) string {
	t.Helper()
	accounts := addHarnessAccount(t, d)
	base := newRouteServerWithAccounts(t, d, r, readers, rd, source, accounts, nil)
	u, _ := url.Parse(base)
	signInHarness(t, u.Host, accounts)
	return base
}

func newRouteServerWithAccounts(t *testing.T, d *db.DB, r *runner.Runner, readers candidate.Readers, rd *reading, source modelSource, accounts *auth.Store, ownModel func(context.Context, int64) bool) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{
		Version:           "test",
		Port:              port,
		Logger:            logger,
		BinaryUploadPaths: []string{"/api/documents"},
		Session:           hasSession(accounts),
	}, func(mux *http.ServeMux) {
		registerAllRoutes(mux, logger, nil, d, time.Now, nil, nil, nil, enqueueRecomputeFit(d, r, logger, rd), t.TempDir(), readers, collect.New(nil, nil, nil, nil, nil, false, nil, logger), r, nil, t.TempDir(), nil, rd, source, nil, accounts, "", nil, features.New(d, nil), ownModel, nil)
	})
	ts := httptest.NewUnstartedServer(h)
	ts.Listener = l
	ts.Start()
	t.Cleanup(ts.Close)
	return ts.URL
}

func apiGet(t *testing.T, base, path string) (map[string]any, int) {
	t.Helper()
	resp, err := http.Get(base + path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return out, resp.StatusCode
}

func apiSend(t *testing.T, method, base, path string, payload any) (map[string]any, int) {
	t.Helper()
	var body io.Reader
	switch v := payload.(type) {
	case string:
		body = strings.NewReader(v)
	case nil:
		body = strings.NewReader("{}")
	default:
		b, _ := json.Marshal(v)
		body = strings.NewReader(string(b))
	}
	req, _ := http.NewRequest(method, base+path, body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return out, resp.StatusCode
}

func waitFor(t *testing.T, timeout time.Duration, check func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("condition not met within", timeout)
}

func waitForDocState(t *testing.T, base string, docID float64, wantState string, timeout time.Duration) {
	t.Helper()
	waitFor(t, timeout, func() bool {
		body, _ := apiGet(t, base, "/api/documents")
		docs, _ := body["documents"].([]any)
		for _, d := range docs {
			dm, _ := d.(map[string]any)
			if dm["id"] == docID && dm["state"] == wantState {
				return true
			}
		}
		return false
	})
}

type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func newTestClock() *testClock      { return &testClock{now: time.Now()} }
func (c *testClock) Now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func insertFullVacancy(t *testing.T, d *db.DB, url, title, company string) (id int64) {
	t.Helper()
	cat := catalog.New(d, func() time.Time { return time.Now() })
	body := "<p>Join our " + title + " team at " + company + ". Full-time position with competitive salary. The role involves building distributed systems and collaborating with cross-functional teams.</p>"
	id, _, err := cat.Upsert(context.Background(), listing.Posting{
		URL:       url,
		Title:     title,
		Company:   company,
		Text:      body,
		TextState: listing.TextFull,
	}, "src")
	if err != nil {
		t.Fatalf("upsert vacancy: %v", err)
	}
	return id
}

func insertProfile(t *testing.T, d *db.DB, id int, roles ...string) {
	t.Helper()
	rolesJSON := `["` + roles[0] + `"`
	for _, r := range roles[1:] {
		rolesJSON += `,"` + r + `"`
	}
	rolesJSON += `]`
	_, err := d.Exec(`INSERT INTO profile (id, account, data) VALUES (?, 1, ?) ON CONFLICT(id) DO UPDATE SET data=excluded.data`,
		id, `{"name":"Tester","targetRoles":`+rolesJSON+`}`)
	if err != nil {
		t.Fatalf("insert profile: %v", err)
	}
}
