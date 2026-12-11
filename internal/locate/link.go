package locate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
)

var (
	ErrUnreadable = errors.New("the page cannot be read")
	ErrMismatch   = errors.New("the page is not this job's page")
)

type Opened struct{ URL, Title, Heading, Text string }

func (f Finder) Match(ctx context.Context, database *db.DB, cat Catalogue, p Opened, candidates []Vacancy) (Vacancy, error) {
	host := ""
	if u, err := url.Parse(p.URL); err == nil {
		host = u.Hostname()
	}
	var found []Vacancy
	for _, c := range candidates {
		v, page, exists, err := load(ctx, database, cat, c.ID)
		if err != nil {
			return Vacancy{}, err
		}
		if !exists || page != "" {
			continue
		}
		if (f.titled(v, p.Title) || f.titled(v, p.Heading)) && (f.names(v, p.Title+" "+p.Text) || f.own(host, v.Company)) {
			found = append(found, v)
		}
	}
	if len(found) != 1 {
		return Vacancy{}, nil
	}
	return found[0], nil
}

func (f Finder) Link(ctx context.Context, database *db.DB, cat Catalogue, id int64, raw string, now time.Time) (Vacancy, error) {
	v, _, exists, err := load(ctx, database, cat, id)
	if err != nil {
		return Vacancy{}, err
	}
	if !exists {
		return Vacancy{}, apperr.NotFound{Message: "Role not found."}
	}
	resp, err := f.get(ctx, raw, true)
	if err != nil {
		return v, fmt.Errorf("%w: %w", ErrUnreadable, err)
	}
	link, ok := f.page(v, cmp.Or(resp.URL, raw), resp.Body, false)
	if !ok {
		return v, ErrMismatch
	}
	return v, save(ctx, database, cat, id, link, now)
}
