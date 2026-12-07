package locate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
)

var (
	ErrUnreadable = errors.New("the page cannot be read")
	ErrMismatch   = errors.New("the page is not this job's page")
)

type Opened struct{ URL, Title, Heading, Text string }

func (f Finder) MatchByTitle(ctx context.Context, database *db.DB, account int64, p Opened) (Vacancy, error) {
	all, err := shortlistedWithoutPage(ctx, database, account)
	if err != nil {
		return Vacancy{}, err
	}
	u, _ := url.Parse(p.URL)
	var found []Vacancy
	for _, v := range all {
		if (f.titled(v, p.Title) || f.titled(v, p.Heading)) && (f.names(v, p.Title+" "+p.Text) || f.own(u.Hostname(), v.Company)) {
			found = append(found, v)
		}
	}
	if len(found) != 1 {
		return Vacancy{}, nil
	}
	return found[0], nil
}

func (f Finder) Link(ctx context.Context, database *db.DB, v Vacancy, raw string, now time.Time) error {
	resp, err := f.get(ctx, raw, true)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	link, ok := f.page(v, cmp.Or(resp.URL, raw), resp.Body, false)
	if !ok {
		return ErrMismatch
	}
	return save(ctx, database, v.ID, link, now)
}
