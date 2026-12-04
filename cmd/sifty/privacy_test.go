package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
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

	for _, q := range []string{"Do you have a disability?", "Are you disabled?"} {
		_, status = callAs(t, base, cookie, "POST", "/api/qa", map[string]any{"question": q, "answer": "prefer-not-to-say-invented"})
		if status != http.StatusUnprocessableEntity {
			t.Errorf("POST /api/qa %q = %d, want 422", q, status)
		}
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

func TestTheDailyRunDeletesLogFilesOlderThanFourteenDays(t *testing.T) {
	dir := t.TempDir()
	logsDir := filepath.Join(dir, logDir)
	if err := os.MkdirAll(logsDir, 0700); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	oldLog := filepath.Join(logsDir, "sifty-old.log")
	recentLog := filepath.Join(logsDir, "sifty-recent.log")
	outsideLog := filepath.Join(dir, "sifty-outside.log")
	for _, f := range []string{oldLog, recentLog, outsideLog} {
		if err := os.WriteFile(f, []byte("invented-log-entry"), 0600); err != nil {
			t.Fatalf("write log file: %v", err)
		}
	}
	fifteenDaysAgo := now.Add(-15 * 24 * time.Hour)
	thirteenDaysAgo := now.Add(-13 * 24 * time.Hour)
	os.Chtimes(oldLog, fifteenDaysAgo, fifteenDaysAgo)
	os.Chtimes(recentLog, thirteenDaysAgo, thirteenDaysAgo)
	os.Chtimes(outsideLog, fifteenDaysAgo, fifteenDaysAgo)

	_, cancel := startServer(t, dir, true)
	t.Cleanup(cancel)

	waitFor(t, 10*time.Second, func() bool {
		_, err := os.Stat(oldLog)
		return os.IsNotExist(err)
	})

	if _, err := os.Stat(recentLog); err != nil {
		t.Errorf("log file 13 days old was unexpectedly deleted: %v", err)
	}
	if _, err := os.Stat(outsideLog); err != nil {
		t.Errorf("log file outside logs/ was unexpectedly deleted: %v", err)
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
