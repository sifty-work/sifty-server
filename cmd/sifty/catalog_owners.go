package main

import (
	"context"
	"time"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/inbox"
)

type catalogOwners struct{}

func newCatalog(database *db.DB, now func() time.Time) *catalog.Catalog {
	return catalog.New(database, now, catalogOwners{})
}

func (catalogOwners) MoveDecisions(ctx context.Context, x catalog.Execer, keep int64, from []int64) error {
	return inbox.MoveDecisions(ctx, x, keep, from)
}

func (catalogOwners) MoveApplications(ctx context.Context, x catalog.Execer, keep int64, from []int64) error {
	return inbox.MoveApplications(ctx, x, keep, from)
}

func (catalogOwners) MoveSaid(ctx context.Context, x catalog.Execer, keep int64, from []int64) error {
	return candidate.MoveSaid(ctx, x, keep, from)
}

func (catalogOwners) MoveReadMarks(ctx context.Context, x catalog.Execer, keep, from int64) error {
	return inbox.MoveReadMarks(ctx, x, keep, from)
}

func (catalogOwners) Clauses() catalog.Clauses {
	return catalog.Clauses{
		VacancyHasNoApplication: inbox.VacancyHasNoApplication,
		VacancyHasNoDecision:    inbox.VacancyHasNoDecision,
		NotExcluded:             inbox.NotExcluded,
	}
}
