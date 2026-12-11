package analysis

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/facts"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type member struct {
	ID, Version   int64
	URL, ApplyURL string
	Marker        string
}

func companyVacancies(ctx context.Context, database *db.DB, cat Catalogue, subject string) ([]member, error) {
	marker, args := facts.AnalysedMarker(DomainWorker, domainVersion)
	args = append(args, subject, time.Now().UTC().Format(time.RFC3339))
	rows, err := database.QueryContext(ctx,
		`SELECT v.id, v.version, v.url, v.apply_url,
		        `+marker+`
		 FROM `+cat.Vacancies+`
		 WHERE `+cat.CompanyKey+`=? AND `+cat.FullText+` AND `+cat.NotExpired+`
		 ORDER BY `+cat.PublishedOrSeen+` DESC, v.id DESC`, args...)
	if err != nil {
		return nil, fmt.Errorf("analysis: company vacancies: %w", err)
	}
	defer rows.Close()
	var out []member
	for rows.Next() {
		var m member
		if err := rows.Scan(&m.ID, &m.Version, &m.URL, &m.ApplyURL, &m.Marker); err != nil {
			return nil, fmt.Errorf("analysis: company vacancies: scan: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

type cachedAnswer struct {
	Version  int
	Hash     string
	Domains  []Domain
	Warnings []Warning
}

func loadAnswer(ctx context.Context, database *db.DB, subject string) (cachedAnswer, bool, error) {
	var c cachedAnswer
	var answer string
	err := database.QueryRowContext(ctx, `SELECT version, hash, answer FROM reader_cache WHERE reader=? AND subject=?`, DomainWorker, subject).Scan(&c.Version, &c.Hash, &answer)
	if err == sql.ErrNoRows {
		return cachedAnswer{}, false, nil
	}
	if err != nil {
		return cachedAnswer{}, false, fmt.Errorf("analysis: reader cache: %w", err)
	}
	var out domainAnswer
	if err := json.Unmarshal([]byte(answer), &out); err != nil {
		return cachedAnswer{}, false, nil
	}
	c.Domains, c.Warnings = out.Domains, out.Warnings
	return c, true, nil
}

func saveAnswer(ctx context.Context, database *db.DB, subject, hash string, answer domainAnswer, now time.Time) error {
	b, err := json.Marshal(answer)
	if err != nil {
		return fmt.Errorf("analysis: reader cache: %w", err)
	}
	if _, err := database.ExecContext(ctx,
		`INSERT OR REPLACE INTO reader_cache (reader, subject, version, hash, answer, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		DomainWorker, subject, domainVersion, hash, string(b), now.UTC().Format(time.RFC3339)); err != nil {
		return fmt.Errorf("analysis: reader cache: save %s: %w", subject, err)
	}
	return nil
}

func ReadSubjects(ctx context.Context, database *db.DB, cat Catalogue, eligible string, args []any) ([]string, error) {
	noDomain, query := facts.NotAnalysedBy(DomainWorker, domainVersion)
	query = append(append(query, time.Now().UTC().Format(time.RFC3339)), args...)
	rows, err := database.QueryContext(ctx,
		`SELECT `+cat.CompanyKey+` AS k FROM `+cat.Vacancies+`
		 WHERE `+cat.FullText+` AND `+cat.HasCompanyKey+` AND `+noDomain+`
		 AND `+cat.NotExpired+`
		 AND `+eligible+`
		 GROUP BY k ORDER BY max(`+cat.PublishedOrSeen+`) DESC, k ASC`, query...)
	if err != nil {
		return nil, fmt.Errorf("analysis: reading subjects: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, fmt.Errorf("analysis: reading subjects: scan: %w", err)
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func QueueReading(ctx context.Context, database *db.DB, cat Catalogue, eligible string, args []any, r *runner.Runner) error {
	subjects, err := ReadSubjects(ctx, database, cat, eligible, args)
	if err != nil {
		return err
	}
	return enqueueNew(r, ReadKind, subjects)
}

func ReadSubjectOf(ctx context.Context, database *db.DB, cat Catalogue, vacancy int64) (string, bool, error) {
	var subject string
	var needed bool
	noDomain, args := facts.NotAnalysedBy(DomainWorker, domainVersion)
	err := database.QueryRowContext(ctx,
		`SELECT `+cat.CompanyKey+`, `+cat.FullText+` AND `+cat.HasCompanyKey+` AND `+noDomain+` FROM `+cat.Vacancies+` WHERE v.id=?`,
		append(args, vacancy)...).Scan(&subject, &needed)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("analysis: reading subject of %d: %w", vacancy, err)
	}
	return subject, needed, nil
}
