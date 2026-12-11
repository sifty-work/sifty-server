package main

import (
	"context"

	"github.com/sifty-works/sifty-server/internal/analysis"
	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type reading struct {
	database *db.DB
	store    *config.Store
	runner   *runner.Runner
	ready    func(kind string) error
}

func (rd *reading) usable() bool {
	if rd == nil || rd.runner == nil {
		return false
	}
	work := models.NamedTask("read_domain").Work
	return rd.ready == nil || rd.ready(work) == nil
}

func (rd *reading) queue(ctx context.Context) error {
	if !rd.usable() {
		return nil
	}
	cfg := rd.store.Get()
	if !cfg.PreciseReadingOn() {
		return nil
	}
	if pc, ok := cfg.Providers[cfg.WorkProviderFor(models.NamedTask("read_domain").Work)]; ok && pc.Cost == "paid" && !cfg.AllowPaidBulk {
		return nil
	}
	visible, args, profileErr := visibleInAProfile(ctx, rd.database)
	if visible == "" {
		return profileErr
	}
	if err := analysis.QueueReading(ctx, rd.database, analysisCatalogue(), inbox.NotExcluded+" AND "+visible+" AND "+inbox.UndecidedAsV+" AND "+fit.NotOnlyBroken, args, rd.runner); err != nil {
		return err
	}
	return profileErr
}

func (rd *reading) opened(ctx context.Context, vacancy int64) error {
	if !rd.usable() {
		return nil
	}
	subject, needed, err := analysis.ReadSubjectOf(ctx, rd.database, analysisCatalogue(), vacancy)
	if err != nil || !needed {
		return err
	}
	_, err = rd.runner.PlaceFirst(runner.Spec{Kind: analysis.ReadKind, Subject: subject, Priority: analysis.OpenedPriority})
	return err
}
