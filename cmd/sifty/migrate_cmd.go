package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
)

func cmdMigrate(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("migrate", flag.ContinueOnError)
	flags.SetOutput(stderr)

	var dataFlag, replayDir string
	flags.StringVar(&dataFlag, "data-dir", "", "data folder (default: $SIFTY_DATA_DIR, then ./data if it exists, then the application folder of this user)")
	flags.StringVar(&replayDir, "replay", "", "answer the source checks of the move from this recorded folder instead of the network")
	if err := flags.Parse(args); err != nil {
		return err
	}

	dataDir, err := filepath.Abs(resolveDataDir(dataFlag))
	if err != nil {
		return fmt.Errorf("resolving data dir: %w", err)
	}
	if err := os.MkdirAll(dataDir, 0700); err != nil {
		return fmt.Errorf("creating data dir %s: %w", dataDir, err)
	}

	lockFile, err := acquireLock(filepath.Join(dataDir, lockFileName))
	if err != nil {
		fmt.Fprintf(stderr, "Another Sifty is already running on this data folder (%s)\n", dataDir)
		return fmt.Errorf("lock: %w", err)
	}
	defer lockFile.Close()

	database, err := db.Open(filepath.Join(dataDir, dbFileName), db.Migrations)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}
	defer database.Close()

	if err := moveSources(database, filepath.Join(dataDir, settingsFileName), replayDir); err != nil {
		fmt.Fprintln(stderr, err)
		return err
	}

	if len(database.Applied) == 0 {
		fmt.Fprintln(stdout, "The database is up to date.")
		return nil
	}
	fmt.Fprintln(stdout, appliedSentence(database.Applied, database.Backup, dataDir))
	return nil
}

func moveSources(database *db.DB, settingsPath, replayDir string) error {
	return config.MoveSources(settingsPath, func(old []config.OldSource) error {
		ctx := context.Background()
		accounts, err := auth.New(database, time.Now).List(ctx, 0)
		if err != nil {
			return fmt.Errorf("listing accounts: %w", err)
		}
		fetcher, err := newFetcher(database, replayDir, false, nil)
		if err != nil {
			return err
		}
		return collect.MoveSources(ctx, database, fetcher, time.Now(), accounts, old)
	})
}

func appliedSentence(applied []int, backup, dataDir string) string {
	first, last := applied[0], applied[len(applied)-1]
	which := fmt.Sprintf("migration %03d", first)
	switch {
	case len(applied) == 2:
		which = fmt.Sprintf("migrations %03d and %03d", first, last)
	case len(applied) > 2:
		which = fmt.Sprintf("migrations %03d–%03d", first, last)
	}
	if backup == "" {
		return fmt.Sprintf("Applied %s; the database was new, so there is no backup.", which)
	}
	rel, err := filepath.Rel(dataDir, backup)
	if err != nil {
		rel = backup
	}
	return fmt.Sprintf("Applied %s; backup %s.", which, filepath.ToSlash(rel))
}
