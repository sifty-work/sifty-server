package main

import (
	"context"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/inbox"
)

type accountOwners struct{}

func (accountOwners) ProfileIDs(ctx context.Context, tx auth.Tx, account int64) ([]int64, error) {
	return candidate.AccountProfileIDs(ctx, tx, account)
}

func (accountOwners) DocumentIDs(ctx context.Context, tx auth.Tx, account int64) ([]int64, error) {
	return candidate.AccountDocumentIDs(ctx, tx, account)
}

func (accountOwners) DeleteApplications(ctx context.Context, tx auth.Tx, profiles []int64) error {
	return inbox.DeleteProfileApplications(ctx, tx, profiles)
}

type profileOwners struct{ database *db.DB }

func (o profileOwners) VacancyTitles(ctx context.Context, ids []int64) (map[int64]string, error) {
	return catalog.VacancyTitles(ctx, o.database, ids)
}

func (o profileOwners) CurrentVacancy(ctx context.Context, id int64) (int64, error) {
	return catalog.CurrentVacancyID(ctx, o.database, id)
}

func (profileOwners) DeleteProfileExclusions(ctx context.Context, x candidate.Execer, account, profile int64) error {
	return inbox.DeleteProfileExclusions(ctx, x, account, profile)
}
