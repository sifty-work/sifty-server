package locate

import (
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

func FindVacancy(ctx context.Context, database *db.DB, canonical func(string) (string, error), atsID func(string) (string, bool), accountID int64, page string) (Vacancy, error) {
	u, _ := url.Parse(page)
	rows, err := database.QueryContext(ctx,
		`SELECT v.id, v.title, v.company, a.value FROM vacancy v LEFT JOIN employer_page e ON e.vacancy=v.id,
		 json_each(json_array(v.url, v.apply_url, e.url)) a
		 WHERE instr(a.value, ?)>0
		   AND EXISTS (
		     SELECT 1 FROM vacancy_seen vs WHERE vs.account=? AND vs.vacancy=v.id
		     UNION ALL
		     SELECT 1 FROM decision d JOIN profile p ON p.id=d.profile WHERE p.account=? AND d.vacancy=v.id
		   )
		 ORDER BY v.id DESC`, u.Hostname(), accountID, accountID)
	if err != nil {
		return Vacancy{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var v Vacancy
		var address string
		if err := rows.Scan(&v.ID, &v.Title, &v.Company, &address); err != nil {
			return Vacancy{}, err
		}
		if c, err := canonical(address); err == nil && c == page {
			return v, nil
		}
	}
	if err := rows.Err(); err != nil {
		return Vacancy{}, err
	}
	rows.Close()
	pageATS, ok := atsID(page)
	if !ok {
		return Vacancy{}, nil
	}
	colonIdx := strings.IndexByte(pageATS, ':')
	if colonIdx < 0 {
		return Vacancy{}, nil
	}
	atsPath := pageATS[colonIdx+1:]
	if atsPath == "" || atsPath == "/" {
		return Vacancy{}, nil
	}
	rows2, err := database.QueryContext(ctx,
		`SELECT v.id, v.title, v.company, v.apply_url FROM vacancy v
		 WHERE instr(v.apply_url, ?)>0
		   AND EXISTS (
		     SELECT 1 FROM vacancy_seen vs WHERE vs.account=? AND vs.vacancy=v.id
		     UNION ALL
		     SELECT 1 FROM decision d JOIN profile p ON p.id=d.profile WHERE p.account=? AND d.vacancy=v.id
		   )
		 ORDER BY v.id DESC`, atsPath, accountID, accountID)
	if err != nil {
		return Vacancy{}, err
	}
	defer rows2.Close()
	for rows2.Next() {
		var v Vacancy
		var applyURL string
		if err := rows2.Scan(&v.ID, &v.Title, &v.Company, &applyURL); err != nil {
			return Vacancy{}, err
		}
		rowATS, ok := atsID(applyURL)
		if ok && rowATS == pageATS {
			return v, nil
		}
	}
	return Vacancy{}, rows2.Err()
}

func save(ctx context.Context, database *db.DB, id int64, l Link, now time.Time) error {
	_, err := database.ExecContext(ctx,
		`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email, quota)
		 SELECT id, ?, ?, ?, ?, ?, ? FROM vacancy WHERE id=?
		 ON CONFLICT(vacancy) DO UPDATE SET url=excluded.url, system=excluded.system, way=excluded.way, searched_at=excluded.searched_at,
		   email=CASE WHEN employer_page.typed=1 THEN employer_page.email ELSE excluded.email END, quota=excluded.quota, manual=0`,
		l.URL, l.System, l.Way, now.UTC().Format(time.RFC3339), l.Email, l.Quota, id)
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

func Unsearched(ctx context.Context, database *db.DB) ([]int64, error) {
	ids, err := database.IDs(ctx,
		`SELECT DISTINCT d.vacancy FROM decision d
		 WHERE d.stage='shortlist'
		   AND NOT EXISTS (SELECT 1 FROM employer_page e WHERE e.vacancy=d.vacancy)
		   AND NOT EXISTS (SELECT 1 FROM job j WHERE j.kind=? AND j.subject=CAST(d.vacancy AS TEXT))
		 ORDER BY d.vacancy`, Kind)
	if err != nil {
		return nil, fmt.Errorf("locate: unsearched: %w", err)
	}
	return ids, nil
}

func Notice(ctx context.Context, database *db.DB) (quota string, err error) {
	err = database.QueryRowContext(ctx, `SELECT COALESCE((SELECT quota FROM employer_page ORDER BY searched_at DESC LIMIT 1), '')`).Scan(&quota)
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
