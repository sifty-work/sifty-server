package candidate

import (
	"context"
	"fmt"
)

type Execer = execer

type Owners interface {
	VacancyTitles(ctx context.Context, ids []int64) (map[int64]string, error)
	CurrentVacancy(ctx context.Context, id int64) (int64, error)
	DeleteProfileExclusions(ctx context.Context, x Execer, account, profile int64) error
}

type TextMatch func(match string, after int64) (string, []any)

func scanID(r rowScanner) (int64, error) {
	var id int64
	err := r.Scan(&id)
	return id, err
}

func AccountProfileIDs(ctx context.Context, q querier, account int64) ([]int64, error) {
	return queryAll(ctx, q, "account profiles", `SELECT id FROM profile WHERE account=? ORDER BY id`, scanID, account)
}

func AccountDocumentIDs(ctx context.Context, q querier, account int64) ([]int64, error) {
	return queryAll(ctx, q, "account documents", `SELECT id FROM document WHERE account=? ORDER BY id`, scanID, account)
}

func titlesOf(ctx context.Context, owners Owners, ids []int64) (map[int64]string, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	titles, err := owners.VacancyTitles(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("candidate: vacancy titles: %w", err)
	}
	return titles, nil
}

func fillQATitles(ctx context.Context, owners Owners, items []QAItem) error {
	var ids []int64
	for _, it := range items {
		if it.Vacancy > 0 {
			ids = append(ids, it.Vacancy)
		}
	}
	titles, err := titlesOf(ctx, owners, ids)
	if err != nil {
		return err
	}
	for i := range items {
		items[i].Title = titles[items[i].Vacancy]
	}
	return nil
}

func fillSaidTitles(ctx context.Context, owners Owners, rows []saidRow) ([]SaidItem, error) {
	var ids []int64
	for _, r := range rows {
		if r.vacancy > 0 {
			ids = append(ids, r.vacancy)
		}
	}
	titles, err := titlesOf(ctx, owners, ids)
	if err != nil {
		return nil, err
	}
	if rows == nil {
		return nil, nil
	}
	items := make([]SaidItem, len(rows))
	for i, r := range rows {
		items[i] = r.item
		items[i].Title = titles[r.vacancy]
	}
	return items, nil
}
