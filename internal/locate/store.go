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
)

func load(ctx context.Context, database *db.DB, id int64) (v Vacancy, page string, exists bool, err error) {
	err = database.QueryRowContext(ctx,
		`SELECT v.id, v.title, v.company, v.url, v.apply_url, COALESCE(e.url,''), e.vacancy IS NOT NULL, COALESCE(e.manual,0)
		 FROM vacancy v LEFT JOIN employer_page e ON e.vacancy=v.id WHERE v.id=?`, id).
		Scan(&v.ID, &v.Title, &v.Company, &v.URL, &v.ApplyURL, &page, &v.Searched, &v.Manual)
	if errors.Is(err, sql.ErrNoRows) {
		return Vacancy{}, "", false, nil
	}
	if err != nil {
		return Vacancy{}, "", false, fmt.Errorf("locate: load vacancy: %w", err)
	}
	return v, page, true, nil
}

func Addresses(ctx context.Context, database *db.DB, vacancy int64) ([]string, error) {
	v, page, exists, err := load(ctx, database, vacancy)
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

func FindVacancy(ctx context.Context, database *db.DB, canonical func(string) (string, error), posting func(string) (string, string, bool), page, embedded string) ([]Vacancy, error) {
	u, _ := url.Parse(page)
	want, path := postingKey(posting, page)
	if want == "" {
		want, path = postingKey(posting, embedded)
	}
	rows, err := database.QueryContext(ctx,
		`SELECT v.id, v.title, v.company, a.value FROM vacancy v LEFT JOIN employer_page e ON e.vacancy=v.id,
		 json_each(json_array(v.url, v.apply_url, e.url)) a WHERE instr(a.value, ?)>0 OR instr(a.value, ?)>0 ORDER BY v.id DESC`,
		u.Hostname(), cmp.Or(path, u.Hostname()))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type hit struct {
		Vacancy
		address string
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.ID, &h.Title, &h.Company, &h.address); err != nil {
			return nil, err
		}
		hits = append(hits, h)
	}
	var found []Vacancy
	for _, same := range []func(string) bool{
		func(a string) bool { c, err := canonical(a); return err == nil && c == page },
		func(a string) bool { k, _ := postingKey(posting, a); return want != "" && k == want },
	} {
		for _, h := range hits {
			if same(h.address) && !slices.ContainsFunc(found, func(v Vacancy) bool { return v.ID == h.ID }) {
				found = append(found, h.Vacancy)
			}
		}
	}
	return found, rows.Err()
}

func save(ctx context.Context, database *db.DB, id int64, l Link, now time.Time) error {
	_, err := database.ExecContext(ctx,
		`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, quota)
		 SELECT id, ?, ?, ?, ?, ?, ? FROM vacancy WHERE id=?
		 ON CONFLICT(vacancy) DO UPDATE SET url=excluded.url, system=excluded.system, way=excluded.way, searched_at=excluded.searched_at,
		   email=CASE WHEN employer_page.typed=1 OR excluded.email='' THEN employer_page.email ELSE excluded.email END, quota=excluded.quota, manual=0
		 WHERE employer_page.url=''`,
		l.URL, l.System, l.Way, now.UTC().Format(time.RFC3339), l.Email, l.Quota, id)
	if err != nil {
		return fmt.Errorf("locate: save: %w", err)
	}
	return nil
}

func shortlistedWithoutPage(ctx context.Context, database *db.DB, account int64) ([]Vacancy, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT DISTINCT v.id, v.title, v.company FROM decision d JOIN profile p ON p.id=d.profile JOIN vacancy v ON v.id=d.vacancy
		 WHERE p.account=? AND d.stage='shortlist' AND NOT EXISTS (SELECT 1 FROM employer_page e WHERE e.vacancy=v.id AND e.url<>'') ORDER BY v.id`, account)
	if err != nil {
		return nil, fmt.Errorf("locate: shortlisted: %w", err)
	}
	defer rows.Close()
	var out []Vacancy
	for rows.Next() {
		var v Vacancy
		if err := rows.Scan(&v.ID, &v.Title, &v.Company); err != nil {
			return nil, fmt.Errorf("locate: shortlisted: %w", err)
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func Held(ctx context.Context, database *db.DB, account, vacancy int64) (Vacancy, string, error) {
	var held bool
	err := database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM decision d JOIN profile p ON p.id=d.profile WHERE p.account=? AND d.vacancy=?)`, account, vacancy).Scan(&held)
	if err != nil {
		return Vacancy{}, "", fmt.Errorf("locate: held: %w", err)
	}
	v, page, exists, err := load(ctx, database, vacancy)
	if err == nil && !(held && exists) {
		err = apperr.NotFound{Message: "Role not found."}
	}
	return v, page, err
}

func Email(ctx context.Context, database *db.DB, vacancy int64) (string, error) {
	var address string
	err := database.QueryRowContext(ctx, `SELECT email FROM employer_page WHERE vacancy=?`, vacancy).Scan(&address)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return address, err
}

func SetEmail(ctx context.Context, database *db.DB, vacancy int64, address string, now time.Time) error {
	if address != "" && (strings.Count(address, "@") != 1 || strings.ContainsAny(address, " \t\r\n")) {
		return apperr.Invalid{Message: "Enter an e-mail address."}
	}
	_, err := database.ExecContext(ctx,
		`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, typed)
		 SELECT id, '', '', '', ?, ?, ? FROM vacancy WHERE id=?
		 ON CONFLICT(vacancy) DO UPDATE SET email=excluded.email, typed=excluded.typed`,
		now.UTC().Format(time.RFC3339), address, address != "", vacancy)
	if err != nil {
		return fmt.Errorf("locate: set e-mail: %w", err)
	}
	return nil
}

type Pending struct{ Account, Vacancy int64 }

func Unsearched(ctx context.Context, database *db.DB) ([]Pending, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT p.account, d.vacancy, MIN(d.decided_at) FROM decision d JOIN profile p ON p.id=d.profile
		 WHERE d.stage='shortlist'
		   AND NOT EXISTS (SELECT 1 FROM employer_page e WHERE e.vacancy=d.vacancy)
		   AND NOT EXISTS (SELECT 1 FROM job j WHERE j.kind=? AND (j.subject=CAST(d.vacancy AS TEXT) OR j.subject LIKE '%:'||d.vacancy))
		 GROUP BY d.vacancy ORDER BY d.vacancy`, Kind)
	if err != nil {
		return nil, fmt.Errorf("locate: unsearched: %w", err)
	}
	defer rows.Close()
	var out []Pending
	for rows.Next() {
		var p Pending
		var at string
		if err := rows.Scan(&p.Account, &p.Vacancy, &at); err != nil {
			return nil, fmt.Errorf("locate: unsearched: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func Notice(ctx context.Context, database *db.DB) (quota string, err error) {
	err = database.QueryRowContext(ctx, `SELECT COALESCE((SELECT quota FROM employer_page WHERE quota<>? ORDER BY searched_at DESC LIMIT 1), '')`, models.CapText).Scan(&quota)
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
