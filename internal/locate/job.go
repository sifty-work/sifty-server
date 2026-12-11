package locate

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/runner"
)

const Kind = "locate"

func ParseSubject(subject string) (account, vacancy int64, err error) {
	if account, vacancy, err = runner.ParseJobSubject(subject); err == nil {
		return account, vacancy, nil
	}
	vacancy, err = strconv.ParseInt(subject, 10, 64)
	return 0, vacancy, err
}

func Run(database *db.DB, cat Catalogue, finder Locator, now func() time.Time, auto, manual time.Duration) func(context.Context, *runner.Job) error {
	return func(ctx context.Context, j *runner.Job) error {
		account, id, err := ParseSubject(j.Subject)
		if err != nil {
			return runner.Permanent(err)
		}
		v, page, exists, err := load(ctx, database, cat, id)
		if err != nil || page != "" || !exists {
			return err
		}
		rel, err := j.Lane(ctx, "net")
		if err != nil {
			return err
		}
		defer rel()
		v.Account = account
		limit := auto
		if v.Manual {
			limit = manual
		}
		sctx, stop := context.WithTimeout(ctx, limit)
		defer stop()
		link, err := finder.Locate(sctx, v, j.Attempts <= 1 && (v.Manual || !v.Searched && j.Priority >= 0))
		if errors.Is(err, fetch.ErrOffline) {
			return runner.Permanent(err)
		}
		if err != nil && (ctx.Err() != nil || sctx.Err() == nil) {
			return err
		}
		return save(ctx, database, cat, id, link, now())
	}
}
