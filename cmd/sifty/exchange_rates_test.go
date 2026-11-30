package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/upkeep"
)

func fitAfterRatesJob(t *testing.T, status int, usd, settings string) (score int, kept map[string]float64) {
	t.Helper()
	dir, replay := t.TempDir(), t.TempDir()
	ecb := `<gesmes:Envelope xmlns:gesmes="http://www.gesmes.org/xml/2002-08-01" xmlns="http://www.ecb.int/vocabulary/2002-08-01/eurofxref"><Cube><Cube time="2026-11-27">` +
		`<Cube currency="USD" rate="` + usd + `"/><Cube currency="GBP" rate="0.5"/><Cube currency="CAD" rate="1.5"/>` +
		`<Cube currency="AUD" rate="1.6"/><Cube currency="CHF" rate="0.9"/><Cube currency="JPY" rate="160"/></Cube></Cube></gesmes:Envelope>`
	index := fmt.Sprintf(`{"entries":[{"url":%q,"status":%d,"content_type":"text/xml","body_file":"ecb.xml"}]}`, upkeep.RatesURL, status)
	for path, text := range map[string]string{filepath.Join(replay, "ecb.xml"): ecb, filepath.Join(replay, "index.json"): index, filepath.Join(dir, "sifty.yaml"): "precise_reading: false\n" + settings} {
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	probe, err := db.Open(filepath.Join(dir, dbFileName), db.Migrations)
	if err != nil {
		t.Fatal(err)
	}
	addHarnessAccount(t, probe)
	defer probe.Close()
	vacancy, _, err := catalog.New(probe, time.Now).Upsert(context.Background(), listing.Posting{
		URL: "https://jobs.example.com/xr1", Title: "Platform Engineer", Company: "Stackworks", TextState: listing.TextFull,
		Text: "<p>Salary: USD 100,000 per year. Fully remote.</p>",
	}, "src")
	eightDaysAgo := time.Now().UTC().Add(-8 * 24 * time.Hour).Format(time.RFC3339)
	_, err2 := probe.Exec(`UPDATE profile SET data=? WHERE id=1`, `{"name":"Tester","targetRoles":["Platform Engineer"],"compensation":{"cashMin":80000,"currency":"EUR","period":"year"}}`)
	_, err3 := probe.Exec(`INSERT INTO job (kind, subject, state, attempts, not_before, progress, error, created, updated) VALUES (?, '', 'done', 1, ?, '', '', ?, ?)`, upkeep.RatesKind, eightDaysAgo, eightDaysAgo, eightDaysAgo)
	if err != nil || err2 != nil || err3 != nil {
		t.Fatal(err, err2, err3)
	}

	ctx, cancel := context.WithCancel(context.Background())
	pr, pw := io.Pipe()
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(ctx, []string{"serve", "--offline", "--replay", replay, "--data-dir", dir, "--port", "0"}, pw, io.Discard)
		pw.Close()
	}()
	defer func() { cancel(); <-done; pr.Close() }()
	go io.Copy(io.Discard, pr)

	waitFor(t, 10*time.Second, func() bool {
		var ready bool
		probe.QueryRow(`SELECT
			(SELECT count(*) FROM job WHERE kind=? AND created > ? AND (state='done' OR (state='queued' AND attempts>=1))) = 1
			AND NOT EXISTS (SELECT 1 FROM job WHERE kind!=? AND state IN ('queued','running'))
			AND EXISTS (SELECT 1 FROM fit WHERE vacancy=? AND state='scored')`,
			upkeep.RatesKind, time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), upkeep.RatesKind, vacancy).Scan(&ready)
		return ready
	})
	probe.QueryRow(`SELECT score FROM fit WHERE vacancy=?`, vacancy).Scan(&score)
	kept = map[string]float64{}
	rows, _ := probe.Query(`SELECT currency, rate FROM exchange_rate`)
	defer rows.Close()
	for rows.Next() {
		var code string
		var rate float64
		rows.Scan(&code, &rate)
		kept[code] = rate
	}
	return score, kept
}

func TestExchangeRatesFromTheCentralBankConvertMoney(t *testing.T) {
	var builtin int
	t.Run("a failed fetch keeps nothing and the built-in rate converts", func(t *testing.T) {
		score, kept := fitAfterRatesJob(t, 500, "2", "")
		if builtin = score; len(kept) != 0 {
			t.Errorf("kept %v", kept)
		}
	})
	t.Run("the fetched rate, in euros per unit, converts", func(t *testing.T) {
		score, kept := fitAfterRatesJob(t, 200, "2", "")
		if len(kept) != 6 || kept["USD"] != 0.5 || score >= builtin {
			t.Errorf("kept %v, Fit %d: want six rates with USD 0.5 and Fit below %d, as 100,000 USD are 50,000 EUR", kept, score, builtin)
		}
	})
	t.Run("a rate that is zero or not a number is not kept", func(t *testing.T) {
		for _, bad := range []string{"0", "many", "NaN", "-3"} {
			score, kept := fitAfterRatesJob(t, 200, bad, "")
			if _, ok := kept["USD"]; ok || len(kept) != 5 || score != builtin {
				t.Errorf("USD %q: kept %v, Fit %d, want the other five and Fit %d from the built-in rate", bad, kept, score, builtin)
			}
		}
	})
	t.Run("a settings rate that differs from the built-in one wins", func(t *testing.T) {
		if score, _ := fitAfterRatesJob(t, 200, "2", "rates:\n  USD: 1\n"); score != builtin {
			t.Errorf("Fit %d, want %d from the settings rate, not from the bank", score, builtin)
		}
	})
}
