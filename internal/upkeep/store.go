package upkeep

import (
	"cmp"
	"context"
	"encoding/xml"
	"fmt"
	"math"
	"slices"
	"strconv"
	"sync/atomic"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
)

const (
	RatesKind = "exchange_rates"
	RatesURL  = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-daily.xml"
)

type Rates struct {
	db   *db.DB
	kept atomic.Pointer[map[string]float64]
}

func NewRates(database *db.DB) *Rates {
	k := &Rates{db: database}
	k.kept.Store(&map[string]float64{})
	return k
}

func (k *Rates) Get() map[string]float64 {
	return *k.kept.Load()
}

func (k *Rates) Load(ctx context.Context) error {
	rows, err := k.db.QueryContext(ctx, `SELECT currency, rate FROM exchange_rate`)
	if err != nil {
		return fmt.Errorf("upkeep: load rates: %w", err)
	}
	defer rows.Close()
	kept := map[string]float64{}
	for rows.Next() {
		var code string
		var rate float64
		if err = rows.Scan(&code, &rate); err != nil {
			break
		}
		kept[code] = rate
	}
	if err = cmp.Or(err, rows.Err()); err != nil {
		return fmt.Errorf("upkeep: load rates: %w", err)
	}
	k.kept.Store(&kept)
	return nil
}

func (k *Rates) Refresh(ctx context.Context, f fetch.Fetcher) error {
	resp, err := f.Get(ctx, RatesURL, fetch.Opt{Accept: "application/xml"})
	if err != nil {
		return err
	}
	var doc struct {
		Day struct {
			Date  string `xml:"time,attr"`
			Rates []struct {
				Currency string `xml:"currency,attr"`
				Rate     string `xml:"rate,attr"`
			} `xml:"Cube"`
		} `xml:"Cube>Cube"`
	}
	if err := xml.Unmarshal(resp.Body, &doc); err != nil {
		return fmt.Errorf("upkeep: unreadable exchange rates: %w", err)
	}
	for _, q := range doc.Day.Rates {
		perEuro, bad := strconv.ParseFloat(q.Rate, 64)
		if bad != nil || !(perEuro > 0) || math.IsInf(perEuro, 0) || !slices.ContainsFunc(config.Currencies, func(c config.Currency) bool { return c.Code == q.Currency }) || math.Abs(1/perEuro-k.Get()[q.Currency]) <= 0.01*k.Get()[q.Currency] {
			continue
		}
		if _, err = k.db.ExecContext(ctx, `INSERT OR REPLACE INTO exchange_rate (currency, rate, date) VALUES (?, ?, ?)`, q.Currency, 1/perEuro, doc.Day.Date); err != nil {
			break
		}
	}
	return cmp.Or(err, k.Load(ctx))
}
