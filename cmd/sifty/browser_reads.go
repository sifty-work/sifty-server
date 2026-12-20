package main

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/sifty-works/sifty-server/internal/collect"
	"github.com/sifty-works/sifty-server/internal/features"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/models"
)

type relayPages struct {
	relay   *models.Relay
	account int64
}

func (p relayPages) Page(ctx context.Context, site, address string) (fetch.BrowserPage, error) {
	a, err := p.relay.Page(ctx, p.account, site, address)
	switch {
	case ctx.Err() != nil:
		return fetch.BrowserPage{}, ctx.Err()
	case err != nil:
		return fetch.BrowserPage{}, fmt.Errorf("%w: %v", fetch.ErrTransient, err)
	case a.Failure != "" || a.Status == 0:
		return fetch.BrowserPage{}, fmt.Errorf("%w: the browser could not read %s", fetch.ErrTransient, address)
	}
	return fetch.BrowserPage{Status: a.Status, ContentType: a.ContentType, URL: a.URL, Body: a.Body}, nil
}

func attachBrowserReads(col *collect.Collector, gate *models.Gate, flags *features.Flags, logger *slog.Logger) {
	col.Browser = &collect.Browser{
		Enabled: func(ctx context.Context, account int64) bool {
			on, err := flags.Enabled(ctx, features.BrowserCollection, account)
			if err != nil {
				logger.WarnContext(ctx, "collect: flag read failed", "flag", features.BrowserCollection, "account", account, "err", err)
			}
			return on
		},
		Present: gate.Relay().Present,
		Pages:   func(account int64) fetch.Browser { return relayPages{gate.Relay(), account} },
	}
}
