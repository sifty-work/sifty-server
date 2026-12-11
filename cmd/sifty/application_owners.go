package main

import (
	"context"

	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/locate"
)

func (c vacancyCatalogue) Vacancy(ctx context.Context, id int64) (locate.Vacancy, bool, error) {
	v, found, err := catalog.VacancyLinksOf(ctx, c.database, id)
	if err != nil || !found {
		return locate.Vacancy{}, false, err
	}
	return locate.Vacancy{ID: v.ID, Title: v.Title, Company: v.Company, URL: v.URL, ApplyURL: v.ApplyURL}, true, nil
}

func (c vacancyCatalogue) AtAddress(ctx context.Context, host, path string) ([]locate.Hit, error) {
	found, err := catalog.AddressHits(ctx, c.database, host, path)
	if err != nil {
		return nil, err
	}
	hits := make([]locate.Hit, len(found))
	for i, h := range found {
		hits[i] = locate.Hit{Vacancy: locate.Vacancy{ID: h.ID, Title: h.Title, Company: h.Company}, Address: h.Address}
	}
	return hits, nil
}

func (vacancyCatalogue) VacancyExists() string { return catalog.VacancyExists }

type applicationLists struct{ database *db.DB }

func (l applicationLists) ShortlistingAccounts(ctx context.Context, vacancy int64) ([]int64, error) {
	return inbox.ShortlistingAccounts(ctx, l.database, vacancy)
}

func (l applicationLists) HasConfirmedApplication(ctx context.Context, account, vacancy int64) (bool, error) {
	return inbox.HasConfirmedApplication(ctx, l.database, account, vacancy)
}
