package locate

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
)

func load(ctx context.Context, database *db.DB, cat Catalogue, id int64) (v Vacancy, page string, exists bool, err error) {
	v, exists, err = cat.Vacancy(ctx, id)
	if err != nil || !exists {
		return Vacancy{}, "", false, err
	}
	err = database.QueryRowContext(ctx, `SELECT url, manual FROM employer_page WHERE vacancy=?`, id).Scan(&page, &v.Manual)
	if errors.Is(err, sql.ErrNoRows) {
		return v, "", true, nil
	}
	if err != nil {
		return Vacancy{}, "", false, fmt.Errorf("locate: load vacancy: %w", err)
	}
	v.Searched = true
	return v, page, true, nil
}

func Addresses(ctx context.Context, database *db.DB, cat Catalogue, vacancy int64) ([]string, error) {
	v, page, exists, err := load(ctx, database, cat, vacancy)
	if err == nil && !exists {
		err = apperr.NotFound{Message: "Role not found."}
	}
	return slices.DeleteFunc([]string{page, v.ApplyURL, v.URL}, func(a string) bool { return a == "" }), err
}

func postingKey(posting func(string) (string, string, bool), raw string) (key, path string) {
	system, canon, ok := posting(raw)
	u, err := url.Parse(canon)
	if !ok || err != nil {
		return "", ""
	}
	return system + u.Path, u.Path
}

func employerPageHits(ctx context.Context, database *db.DB, cat Catalogue, host, path string) ([]Hit, error) {
	rows, err := database.QueryContext(ctx, `SELECT vacancy, url FROM employer_page WHERE instr(url, ?)>0 OR instr(url, ?)>0`, host, path)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type page struct {
		vacancy int64
		address string
	}
	var pages []page
	for rows.Next() {
		var p page
		if err := rows.Scan(&p.vacancy, &p.address); err != nil {
			return nil, err
		}
		pages = append(pages, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var hits []Hit
	for _, p := range pages {
		v, ok, err := cat.Vacancy(ctx, p.vacancy)
		if err != nil {
			return nil, err
		}
		if ok {
			hits = append(hits, Hit{Vacancy: v, Address: p.address})
		}
	}
	return hits, nil
}

func FindVacancy(ctx context.Context, database *db.DB, cat Catalogue, canonical func(string) (string, error), posting func(string) (string, string, bool), page, embedded string) ([]Vacancy, error) {
	u, _ := url.Parse(page)
	want, path := postingKey(posting, page)
	if want == "" {
		want, path = postingKey(posting, embedded)
	}
	host, needle := u.Hostname(), cmp.Or(path, u.Hostname())
	hits, err := cat.AtAddress(ctx, host, needle)
	if err != nil {
		return nil, err
	}
	pages, err := employerPageHits(ctx, database, cat, host, needle)
	if err != nil {
		return nil, err
	}
	hits = append(hits, pages...)
	slices.SortStableFunc(hits, func(a, b Hit) int { return cmp.Compare(b.ID, a.ID) })
	var found []Vacancy
	for _, same := range []func(string) bool{
		func(a string) bool { c, err := canonical(a); return err == nil && c == page },
		func(a string) bool { k, _ := postingKey(posting, a); return want != "" && k == want },
	} {
		for _, h := range hits {
			if same(h.Address) && !slices.ContainsFunc(found, func(v Vacancy) bool { return v.ID == h.ID }) {
				found = append(found, h.Vacancy)
			}
		}
	}
	return found, nil
}

func save(ctx context.Context, database *db.DB, cat Catalogue, id int64, l Link, now time.Time) error {
	_, err := database.ExecContext(ctx,
		`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, quota)
		 SELECT ?, ?, ?, ?, ?, ?, ? WHERE `+cat.VacancyExists()+`
		 ON CONFLICT(vacancy) DO UPDATE SET url=excluded.url, system=excluded.system, way=excluded.way, searched_at=excluded.searched_at,
		   email=CASE WHEN employer_page.typed=1 OR excluded.email='' THEN employer_page.email ELSE excluded.email END, quota=excluded.quota, manual=0
		 WHERE employer_page.url=''`,
		id, l.URL, l.System, l.Way, now.UTC().Format(time.RFC3339), l.Email, l.Quota, id)
	if err != nil {
		return fmt.Errorf("locate: save: %w", err)
	}
	return nil
}

func Email(ctx context.Context, database *db.DB, vacancy int64) (string, error) {
	var address string
	err := database.QueryRowContext(ctx, `SELECT email FROM employer_page WHERE vacancy=?`, vacancy).Scan(&address)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return address, err
}

func SetEmail(ctx context.Context, database *db.DB, cat Catalogue, vacancy int64, address string, now time.Time) error {
	if address != "" && (strings.Count(address, "@") != 1 || strings.ContainsAny(address, " \t\r\n")) {
		return apperr.Invalid{Message: "Enter an e-mail address."}
	}
	_, err := database.ExecContext(ctx,
		`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, typed)
		 SELECT ?, '', '', '', ?, ?, ? WHERE `+cat.VacancyExists()+`
		 ON CONFLICT(vacancy) DO UPDATE SET email=excluded.email, typed=excluded.typed`,
		vacancy, now.UTC().Format(time.RFC3339), address, address != "", vacancy)
	if err != nil {
		return fmt.Errorf("locate: set e-mail: %w", err)
	}
	return nil
}

type Pending struct{ Account, Vacancy int64 }

func Unsearched(ctx context.Context, database *db.DB, firstShortlists string) ([]Pending, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT s.account, s.vacancy FROM `+firstShortlists+`
		 WHERE NOT EXISTS (SELECT 1 FROM employer_page e WHERE e.vacancy=s.vacancy)
		   AND NOT `+runner.JobOfKindForVacancyAsS+`
		 ORDER BY s.vacancy`, Kind)
	if err != nil {
		return nil, fmt.Errorf("locate: unsearched: %w", err)
	}
	defer rows.Close()
	var out []Pending
	for rows.Next() {
		var p Pending
		if err := rows.Scan(&p.Account, &p.Vacancy); err != nil {
			return nil, fmt.Errorf("locate: unsearched: %w", err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("locate: unsearched: %w", err)
	}
	return out, nil
}

func Notice(ctx context.Context, database *db.DB) (quota string, err error) {
	err = database.QueryRowContext(ctx, `SELECT COALESCE((SELECT quota FROM employer_page WHERE quota IN ('', ?) ORDER BY searched_at DESC LIMIT 1), '')`, models.SharedQuotaText).Scan(&quota)
	return quota, err
}

func RequestSearch(ctx context.Context, database *db.DB, vacancy int64) error {
	_, err := database.ExecContext(ctx, `UPDATE employer_page SET manual=1 WHERE vacancy=? AND url=''`, vacancy)
	return err
}

func Page(ctx context.Context, database *db.DB, vacancy int64) (url, note string, err error) {
	err = database.QueryRowContext(ctx, `SELECT COALESCE(MAX(url),''), COALESCE(MAX(CASE WHEN email<>'' THEN 'Apply by e-mail: '||email ELSE quota END),'') FROM employer_page WHERE vacancy=?`, vacancy).Scan(&url, &note)
	return url, note, err
}
