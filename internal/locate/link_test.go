package locate_test

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/locate"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type linkingLocator struct {
	link  func(context.Context) error
	found string
	asked int
}

func (l *linkingLocator) Locate(ctx context.Context, _ locate.Vacancy, _ bool) (locate.Link, error) {
	l.asked++
	if l.link != nil {
		if err := l.link(ctx); err != nil {
			return locate.Link{}, err
		}
	}
	return locate.Link{URL: l.found, System: "site", Way: locate.WayWeb}, nil
}

func runLocate(t *testing.T, database *db.DB, loc locate.Locator, subject string) {
	t.Helper()
	r := runner.New(database, map[string]int{"net": 1}, time.Now, slog.Default())
	r.Register(runner.Kind{Name: locate.Kind, Run: locate.Run(database, loc, time.Now, time.Minute, time.Minute)})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go r.Start(ctx)
	count := func() (n int) {
		database.QueryRow(`SELECT count(*) FROM job WHERE kind=? AND subject=? AND state='done'`, locate.Kind, subject).Scan(&n)
		return n
	}
	before := count()
	if _, err := r.Enqueue(runner.Spec{Kind: locate.Kind, Subject: subject}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if count() > before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("the locate job did not finish")
}

func TestALinkedEmployerPageIsNotReplacedByALaterSearch(t *testing.T) {
	const linked, found = "https://invaraxis.com/careers/platform-engineer", "https://careers.invaraxis.com/other/platform-engineer"
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	if _, err := database.Exec(`INSERT INTO vacancy (id, identity, title, company, url, apply_url, first_seen, last_seen) VALUES (1, 'board-1', 'Platform Engineer', 'Invaraxis', 'https://board.example/jobs/1', '', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	web := fetchtest.NewMap()
	web.Set(linked, page(linked, "Platform Engineer | Invaraxis", ""))
	vacancy := locate.Vacancy{ID: 1, Title: "Platform Engineer", Company: "Invaraxis"}
	stored := func() string {
		var address string
		database.QueryRow(`SELECT COALESCE(MAX(url),'') FROM employer_page WHERE vacancy=1`).Scan(&address)
		return address
	}

	t.Run("a job loaded before the link saves its own find after it", func(t *testing.T) {
		loc := &linkingLocator{found: found, link: func(ctx context.Context) error {
			return finder(t, web).Link(ctx, database, vacancy, linked, time.Now())
		}}
		runLocate(t, database, loc, "1:1")
		if got := stored(); got != linked {
			t.Errorf("employer page = %q, want the linked %q", got, linked)
		}
	})

	t.Run("a search requested on a linked vacancy changes nothing", func(t *testing.T) {
		if err := locate.RequestSearch(context.Background(), database, 1); err != nil {
			t.Fatal(err)
		}
		loc := &linkingLocator{found: found}
		runLocate(t, database, loc, "1:1")
		if got := stored(); loc.asked != 0 || got != linked {
			t.Errorf("searched %d times, employer page = %q, want no search and %q", loc.asked, got, linked)
		}
	})
}
