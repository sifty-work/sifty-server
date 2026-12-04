package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

var retentionBase = time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)

func expiryPosting(url string, expires time.Time) listing.Posting {
	return listing.Posting{
		URL:       url,
		Title:     "Data Engineer",
		Company:   "RetentionCo",
		Text:      "Job description.",
		TextState: listing.TextFull,
		Expires:   expires,
	}
}

func runRetentionJob(t *testing.T, d *db.DB, cat *catalog.Catalog, now time.Time) runner.Job {
	t.Helper()
	return runRetentionJobWithLimit(t, d, cat, now, 0)
}

func runRetentionJobWithLimit(t *testing.T, d *db.DB, cat *catalog.Catalog, now time.Time, months int) runner.Job {
	t.Helper()
	return runRetentionJobIn(t, d, cat, now, months, t.TempDir())
}

func runRetentionJobIn(t *testing.T, d *db.DB, cat *catalog.Catalog, now time.Time, months int, filesDir string) runner.Job {
	t.Helper()
	r := runner.New(d, nil, func() time.Time { return now }, slog.Default())
	path := filepath.Join(t.TempDir(), "sifty.yaml")
	if months > 0 {
		if err := os.WriteFile(path, []byte(fmt.Sprintf("collection:\n  max_age_months: %d\n", months)), 0600); err != nil {
			t.Fatalf("write settings: %v", err)
		}
	}
	store, _, err := config.Open(path)
	if err != nil {
		t.Fatalf("open settings: %v", err)
	}
	registerJobKinds(r, d, store, fixedModel{&models.FakeModel{}}, cat, fetchtest.NewMap(), slog.New(slog.NewTextHandler(io.Discard, nil)), false, func() time.Time { return now }, nil, nil, filesDir, t.TempDir())
	r.Enqueue(runner.Spec{Kind: "retention"})
	rCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Start(rCtx)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := r.Last("retention"); ok && j.State == "done" {
			return j
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("retention job did not complete")
	return runner.Job{}
}

func TestRetentionExpiredVacanciesWithoutApplicationRemoved(t *testing.T) {
	d := openTestDB(t)
	now := retentionBase
	twoDaysAgo := now.Add(-48 * time.Hour)
	fewHoursAgo := now.Add(-6 * time.Hour)

	cat := catalog.New(d, func() time.Time { return now })
	ctx := context.Background()

	id1, _, _ := cat.Upsert(ctx, expiryPosting("https://example.com/jobs/e1", twoDaysAgo), "src")
	id2, _, _ := cat.Upsert(ctx, expiryPosting("https://example.com/jobs/e2", twoDaysAgo), "src")
	d.Exec(`INSERT INTO application (vacancy,applied_at,profile,profile_name) VALUES (?,?,1,'Tester')`,
		id2, now.Format(time.RFC3339))
	id3, _, _ := cat.Upsert(ctx, expiryPosting("https://example.com/jobs/e3", fewHoursAgo), "src")
	id4, _, _ := cat.Upsert(ctx, listing.Posting{
		URL: "https://example.com/jobs/e4", Title: "Analyst", Company: "RetentionCo",
		TextState: listing.TextFull,
	}, "src")
	id5, _, _ := cat.Upsert(ctx, expiryPosting("https://example.com/jobs/e5", now.Add(7*24*time.Hour)), "src")
	d.Exec(`INSERT INTO profile (id,data) VALUES (1,'{"name":"P1"}') ON CONFLICT DO NOTHING`)
	id6, _, _ := cat.Upsert(ctx, expiryPosting("https://example.com/jobs/e6", twoDaysAgo), "src")
	d.Exec(`INSERT OR REPLACE INTO decision (profile,vacancy,stage,reason,decided_at) VALUES (1,?,'shortlist','',?)`,
		id6, now.Format(time.RFC3339))
	id7, _, _ := cat.Upsert(ctx, expiryPosting("https://example.com/jobs/e7", twoDaysAgo), "src")
	d.Exec(`INSERT OR REPLACE INTO decision (profile,vacancy,stage,reason,decided_at) VALUES (1,?,'dismissed','',?)`,
		id7, now.Format(time.RFC3339))

	runRetentionJob(t, d, cat, now)

	for _, id := range []int64{id1, id6, id7} {
		var cnt int
		d.QueryRow(`SELECT count(*) FROM vacancy WHERE id=?`, id).Scan(&cnt)
		if cnt != 0 {
			t.Errorf("vacancy %d should be removed, still present", id)
		}
	}
	for _, id := range []int64{id2, id3, id4, id5} {
		var cnt int
		d.QueryRow(`SELECT count(*) FROM vacancy WHERE id=?`, id).Scan(&cnt)
		if cnt != 1 {
			t.Errorf("vacancy %d should be kept, not found", id)
		}
	}

	_, out, err := cat.Upsert(ctx, expiryPosting("https://example.com/jobs/e1", twoDaysAgo), "src")
	if err != nil {
		t.Fatalf("re-upsert after removal: %v", err)
	}
	if out != catalog.OutcomeTombstoned {
		t.Errorf("tombstone after removal: got %v, want OutcomeTombstoned", out)
	}
}

func TestRetentionSecondRunRemovesNothing(t *testing.T) {
	d := openTestDB(t)
	now := retentionBase
	cat := catalog.New(d, func() time.Time { return now })
	ctx := context.Background()

	cat.Upsert(ctx, expiryPosting("https://example.com/jobs/once", now.Add(-48*time.Hour)), "src")

	j1 := runRetentionJob(t, d, cat, now)
	if j1.Done != 1 {
		t.Fatalf("first run: done=%d, want 1", j1.Done)
	}
	j2 := runRetentionJob(t, d, cat, now)
	if j2.Done != 0 {
		t.Errorf("second run: done=%d, want 0", j2.Done)
	}
}

func TestRetentionRemovesUndecidedVacanciesOlderThanCollectionAgeLimit(t *testing.T) {
	d := openTestDB(t)
	now := retentionBase
	day := 24 * time.Hour
	cat := catalog.New(d, func() time.Time { return now })
	ctx := context.Background()
	d.Exec(`INSERT INTO profile (id,data) VALUES (2,'{"name":"P2"}')`)
	decide := func(profile int, stage string) func(int64) {
		return func(id int64) {
			d.Exec(`INSERT INTO decision (profile,vacancy,stage,reason,decided_at) VALUES (?,?,?,'',?)`,
				profile, id, stage, now.Format(time.RFC3339))
		}
	}
	apply := func(id int64) {
		d.Exec(`INSERT INTO application (vacancy,applied_at,profile,profile_name) VALUES (?,?,1,'P1')`, id, now.Format(time.RFC3339))
	}
	cases := []struct {
		name                 string
		published, seen, exp time.Time
		mark                 func(int64)
		removed              bool
	}{
		{"published 40 days ago", now.Add(-40 * day), time.Time{}, time.Time{}, nil, true},
		{"published 25 days ago", now.Add(-25 * day), time.Time{}, time.Time{}, nil, false},
		{"undated first seen 40 days ago", time.Time{}, now.Add(-40 * day), time.Time{}, nil, true},
		{"undated first seen 10 days ago", time.Time{}, now.Add(-10 * day), time.Time{}, nil, false},
		{"published 25 days ago first seen 60 days ago", now.Add(-25 * day), now.Add(-60 * day), time.Time{}, nil, false},
		{"shortlisted", now.Add(-40 * day), time.Time{}, time.Time{}, decide(1, "shortlist"), false},
		{"dismissed", now.Add(-40 * day), time.Time{}, time.Time{}, decide(1, "dismissed"), false},
		{"decided in the second profile only", now.Add(-40 * day), time.Time{}, time.Time{}, decide(2, "shortlist"), false},
		{"applied", now.Add(-40 * day), time.Time{}, time.Time{}, func(id int64) { decide(1, "applied")(id); apply(id) }, false},
		{"application without decision", now.Add(-40 * day), time.Time{}, time.Time{}, apply, false},
		{"expired recent", now.Add(-5 * day), time.Time{}, now.Add(-2 * day), nil, true},
	}
	ids := make([]int64, len(cases))
	postings := make([]listing.Posting, len(cases))
	for i, c := range cases {
		p := expiryPosting(fmt.Sprintf("https://example.com/jobs/age%d", i), c.exp)
		p.Published = c.published
		postings[i] = p
		ids[i], _, _ = cat.Upsert(ctx, p, "src")
		if !c.seen.IsZero() {
			d.Exec(`UPDATE vacancy SET first_seen=? WHERE id=?`, c.seen.Format(time.RFC3339), ids[i])
		}
		if c.mark != nil {
			c.mark(ids[i])
		}
	}

	t.Run("no limit set keeps the old undecided vacancy", func(t *testing.T) {
		if j := runRetentionJobWithLimit(t, d, cat, now, 0); j.Done != 1 {
			t.Errorf("removed count: got %d, want 1", j.Done)
		}
		var cnt int
		d.QueryRow(`SELECT count(*) FROM vacancy WHERE id=?`, ids[0]).Scan(&cnt)
		if cnt != 1 {
			t.Error("old undecided vacancy removed without a limit")
		}
	})

	if j := runRetentionJobWithLimit(t, d, cat, now, 1); j.Done != 2 {
		t.Errorf("removed count: got %d, want 2", j.Done)
	}

	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var cnt int
			d.QueryRow(`SELECT count(*) FROM vacancy WHERE id=?`, ids[i]).Scan(&cnt)
			if (cnt == 0) != c.removed {
				t.Errorf("removed=%v, want %v", cnt == 0, c.removed)
			}
			if c.removed {
				if _, out, _ := cat.Upsert(ctx, postings[i], "src"); out != catalog.OutcomeTombstoned {
					t.Errorf("collection after removal: got %v, want OutcomeTombstoned", out)
				}
			}
		})
	}
}

func retentionStamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func makeRetentionMember(t *testing.T, d *db.DB, login string, clockTime time.Time) int64 {
	t.Helper()
	accounts := auth.New(d, func() time.Time { return clockTime })
	id, err := accounts.Add(context.Background(), login, "password-secure!")
	if err != nil {
		t.Fatalf("add %s: %v", login, err)
	}
	d.Exec(`UPDATE account SET role = 'member', state = 'active' WHERE id = ?`, id)
	d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Default"}')`, id)
	if _, _, err := accounts.SignIn(context.Background(), login, "password-secure!", "127.0.0.1"); err != nil {
		t.Fatalf("sign in %s: %v", login, err)
	}
	return id
}

func TestTheDailyRunDeletesOnlyAMemberAccountUnusedForTwelveMonths(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	now := retentionBase
	thirteenMonthsAgo := now.AddDate(-1, -1, 0)
	yesterday := now.Add(-25 * time.Hour)
	filesDir := t.TempDir()
	cat := catalog.New(d, func() time.Time { return now })

	idA := makeRetentionMember(t, d, "member-old", thirteenMonthsAgo)
	vacID, _, _ := cat.Upsert(ctx, listing.Posting{URL: "https://jobs.example.com/shared", Title: "Engineer", Company: "SharedCo", TextState: listing.TextFull, Text: "text"}, "src")
	var profA int64
	d.QueryRow(`SELECT id FROM profile WHERE account = ?`, idA).Scan(&profA)
	d.Exec(`INSERT INTO application (vacancy, applied_at, profile, profile_name) VALUES (?, ?, ?, 'P')`, vacID, retentionStamp(thirteenMonthsAgo), profA)
	aDir := filepath.Join(filesDir, strconv.FormatInt(idA, 10))
	os.MkdirAll(aDir, 0700)

	idB := makeRetentionMember(t, d, "member-renewed", thirteenMonthsAgo)
	tokenB, _, _ := auth.New(d, func() time.Time { return now.Add(-48 * time.Hour) }).SignIn(ctx, "member-renewed", "password-secure!", "127.0.0.1")
	d.Exec(`UPDATE account SET last_sign_in = '', last_seen = '' WHERE id = ?`, idB)
	auth.New(d, func() time.Time { return yesterday }).Session(ctx, tokenB)
	bDir := filepath.Join(filesDir, strconv.FormatInt(idB, 10))
	os.MkdirAll(bDir, 0700)

	idC := makeRetentionMember(t, d, "member-recent", now.AddDate(0, -11, 0))
	idD, _ := auth.New(d, func() time.Time { return yesterday }).Add(ctx, "member-new", "password-secure!")
	d.Exec(`UPDATE account SET role = 'member', state = 'active' WHERE id = ?`, idD)
	accountsOld := auth.New(d, func() time.Time { return thirteenMonthsAgo })
	idE, _ := accountsOld.Add(ctx, "admin-old", "password-secure!")
	accountsOld.SignIn(ctx, "admin-old", "password-secure!", "127.0.0.1")
	idG := makeRetentionMember(t, d, "member-disabled", thirteenMonthsAgo)
	d.Exec(`UPDATE account SET state = 'disabled' WHERE id = ?`, idG)

	runRetentionJobIn(t, d, cat, now, 0, filesDir)

	for _, tc := range []struct {
		id       int64
		name     string
		wantKept bool
	}{
		{idA, "member with 13-month-old last_seen", false},
		{idB, "member renewed yesterday", true},
		{idC, "member last seen 11 months ago", true},
		{idD, "member created yesterday, never signed in", true},
		{idE, "administrator with 13-month-old session", true},
		{idG, "disabled member last seen 13 months ago", false},
	} {
		var cnt int
		d.QueryRow(`SELECT count(*) FROM account WHERE id = ?`, tc.id).Scan(&cnt)
		if tc.wantKept && cnt == 0 {
			t.Errorf("%s: account was deleted, want kept", tc.name)
		}
		if !tc.wantKept && cnt != 0 {
			t.Errorf("%s: account was kept, want deleted", tc.name)
		}
	}
	if _, err := os.Stat(aDir); !os.IsNotExist(err) {
		t.Error("member-old files should be removed")
	}
	if _, err := os.Stat(bDir); err != nil {
		t.Errorf("member-renewed files should be kept: %v", err)
	}
	var cnt int
	d.QueryRow(`SELECT count(*) FROM profile WHERE account = ?`, idB).Scan(&cnt)
	if cnt == 0 {
		t.Error("member-renewed profile should be kept")
	}
	d.QueryRow(`SELECT count(*) FROM vacancy WHERE id = ?`, vacID).Scan(&cnt)
	if cnt != 1 {
		t.Error("shared vacancy should stay after member purge")
	}
}

func TestTheDailyRunClearsAddressesAfterADayAndWaitlistEmailsAfterAYear(t *testing.T) {
	d := openTestDB(t)
	now := retentionBase
	cat := catalog.New(d, func() time.Time { return now })
	at := func(ago time.Duration) string { return now.Add(-ago).UTC().Format(time.RFC3339) }

	d.Exec(`INSERT INTO waitlist (email,joined_at,address,network) VALUES ('w25h@example.com',?,'203.0.113.1','203.0.113.0/24')`, at(25*time.Hour))
	d.Exec(`INSERT INTO waitlist (email,joined_at,address,network) VALUES ('w1h@example.com',?,'203.0.113.2','203.0.113.0/24')`, at(time.Hour))
	d.Exec(`INSERT INTO waitlist (email,joined_at,address,network) VALUES ('w13m@example.com',?,'203.0.113.3','203.0.113.0/24')`, now.AddDate(-1, -1, 0).UTC().Format(time.RFC3339))

	d.Exec(`INSERT INTO signup (email, token_hash, created_at, address, network) VALUES ('s25h@example.com', 'h1', ?, '10.0.0.1', '10.0.0.0/24')`, at(25*time.Hour))
	d.Exec(`INSERT INTO signup (email, token_hash, created_at, address, network) VALUES ('s1h@example.com', 'h2', ?, '10.0.0.2', '10.0.0.0/24')`, at(time.Hour))

	d.Exec(`INSERT INTO account (login, password, created_at, role, state, email, address, network, models) VALUES ('a25h', '!', ?, 'member', 'active', 'a25h@example.com', '192.0.2.1', '192.0.2.0/24', 0)`, at(25*time.Hour))
	d.Exec(`INSERT INTO account (login, password, created_at, role, state, email, address, network, models) VALUES ('a1h', '!', ?, 'member', 'active', 'a1h@example.com', '192.0.2.2', '192.0.2.0/24', 0)`, at(time.Hour))

	runRetentionJob(t, d, cat, now)

	acct := func(email string) string {
		var addr, network string
		d.QueryRow(`SELECT COALESCE(address,''), COALESCE(network,'') FROM account WHERE email=?`, email).Scan(&addr, &network)
		return addr + "|" + network
	}
	if got := acct("a25h@example.com"); got != "|" {
		t.Errorf("account a25h: address|network = %q, want cleared", got)
	}
	if got := acct("a1h@example.com"); got != "192.0.2.2|192.0.2.0/24" {
		t.Errorf("account a1h: address|network = %q, want kept", got)
	}

	wl := func(email string) string {
		var addr, network string
		d.QueryRow(`SELECT COALESCE(address,''), COALESCE(network,'') FROM waitlist WHERE email=?`, email).Scan(&addr, &network)
		return addr + "|" + network
	}

	if got := wl("w25h@example.com"); got != "|" {
		t.Errorf("waitlist w25h: address|network = %q, want cleared", got)
	}
	if got := wl("w1h@example.com"); got != "203.0.113.2|203.0.113.0/24" {
		t.Errorf("waitlist w1h: address|network = %q, want kept", got)
	}
	var cnt int
	d.QueryRow(`SELECT count(*) FROM waitlist WHERE email = 'w13m@example.com'`).Scan(&cnt)
	if cnt != 0 {
		t.Error("waitlist row joined 13 months ago should be deleted")
	}
	d.QueryRow(`SELECT count(*) FROM signup WHERE email = 's25h@example.com'`).Scan(&cnt)
	if cnt != 0 {
		t.Error("signup row older than 24 hours should be deleted")
	}
	d.QueryRow(`SELECT count(*) FROM signup WHERE email = 's1h@example.com'`).Scan(&cnt)
	if cnt != 1 {
		t.Error("signup row under 24 hours old should be kept")
	}
}
