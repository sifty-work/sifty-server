package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

func TestApplicationFormAnswersNeverReachTheServer(t *testing.T) {
	dir := t.TempDir()
	port, cancel := startServer(t, dir, true)
	defer cancel()
	base := fmt.Sprintf("http://127.0.0.1:%d", port)
	cookie := cookieOf(base)

	_, status := callAs(t, base, cookie, "PATCH", "/api/me", map[string]any{"demographics": map[string]any{"gender": "Man"}})
	if status != http.StatusUnprocessableEntity {
		t.Errorf("PATCH /api/me with demographics = %d, want 422", status)
	}

	_, status = callAs(t, base, cookie, "POST", "/api/qa", map[string]any{"question": "Do you have a disability?", "answer": "prefer-not-to-say-invented"})
	if status != http.StatusUnprocessableEntity {
		t.Errorf("POST /api/qa disability question = %d, want 422", status)
	}

	d, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer d.Close()
	vacancy := insertFullVacancy(t, d, "https://boards.example.test/acme/jobs/8899", "Data Engineer", "Acme")
	form := formread.Form{
		URL:    "https://boards.example.test/acme/jobs/8899/apply",
		System: "page",
		Fields: []formread.Field{
			{ID: "eeo_disability", Label: "Disability status", Kind: formread.KindChoice, Options: []string{"Yes", "No", "Prefer not to say"}},
		},
	}
	if err := formread.Save(context.Background(), d, harnessID, vacancy, form, formread.StateRead, "", time.Now()); err != nil {
		t.Fatalf("save form: %v", err)
	}
	_, status = callAs(t, base, cookie, "PATCH", fmt.Sprintf("/api/vacancies/%d/application/fields/eeo_disability", vacancy), map[string]any{"values": []string{"Yes"}, "revision": 0})
	if status != http.StatusUnprocessableEntity {
		t.Errorf("PATCH disability form field = %d, want 422", status)
	}
}

func runRetentionInLogsDir(t *testing.T, now time.Time, logsDir string) {
	t.Helper()
	d := openTestDB(t)
	r := runner.New(d, nil, func() time.Time { return now }, slog.Default())
	path := filepath.Join(t.TempDir(), "sifty.yaml")
	store, _, err := config.Open(path)
	if err != nil {
		t.Fatalf("open settings: %v", err)
	}
	cat := catalog.New(d, func() time.Time { return now })
	registerJobKinds(r, d, store, fixedModel{&models.FakeModel{}}, cat, fetchtest.NewMap(), slog.New(slog.NewTextHandler(io.Discard, nil)), false, func() time.Time { return now }, nil, nil, t.TempDir(), logsDir)
	r.Enqueue(runner.Spec{Kind: "retention"})
	rCtx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Start(rCtx)
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if j, ok := r.Last("retention"); ok && j.State == "done" {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("retention job did not complete")
}

func TestTheDailyRunDeletesLogFilesOlderThanFourteenDays(t *testing.T) {
	now := retentionBase
	logsDir := t.TempDir()
	dataDir := t.TempDir()

	oldLog := filepath.Join(logsDir, "sifty-2024-05-17.log")
	recentLog := filepath.Join(logsDir, "sifty-2024-05-19.log")
	outsideLog := filepath.Join(dataDir, "sifty-2024-05-17.log")
	for _, f := range []string{oldLog, recentLog, outsideLog} {
		if err := os.WriteFile(f, []byte("invented-log-entry"), 0600); err != nil {
			t.Fatalf("write log file %s: %v", f, err)
		}
	}
	fifteenDaysAgo := now.Add(-15 * 24 * time.Hour)
	thirteenDaysAgo := now.Add(-13 * 24 * time.Hour)
	os.Chtimes(oldLog, fifteenDaysAgo, fifteenDaysAgo)
	os.Chtimes(recentLog, thirteenDaysAgo, thirteenDaysAgo)
	os.Chtimes(outsideLog, fifteenDaysAgo, fifteenDaysAgo)

	runRetentionInLogsDir(t, now, logsDir)

	if _, err := os.Stat(oldLog); !os.IsNotExist(err) {
		t.Errorf("log file 15 days old was not deleted (err=%v)", err)
	}
	if _, err := os.Stat(recentLog); err != nil {
		t.Errorf("log file 13 days old was unexpectedly deleted: %v", err)
	}
	if _, err := os.Stat(outsideLog); err != nil {
		t.Errorf("log file outside logsDir was unexpectedly deleted: %v", err)
	}

	fakeClock := time.Date(2024, 6, 1, 23, 59, 59, 0, time.UTC)
	rotDir := t.TempDir()
	logFile := &rotatingLogFile{dir: rotDir, now: func() time.Time { return fakeClock }}
	defer logFile.Close()
	if _, err := logFile.Write([]byte("invented-before-midnight\n")); err != nil {
		t.Fatalf("write before midnight: %v", err)
	}
	fakeClock = time.Date(2024, 6, 2, 0, 0, 1, 0, time.UTC)
	if _, err := logFile.Write([]byte("invented-after-midnight\n")); err != nil {
		t.Fatalf("write after midnight: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rotDir, "sifty-2024-06-01.log")); err != nil {
		t.Errorf("before-midnight log file: %v", err)
	}
	if _, err := os.Stat(filepath.Join(rotDir, "sifty-2024-06-02.log")); err != nil {
		t.Errorf("after-midnight log file: %v", err)
	}
}
