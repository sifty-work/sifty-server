package analysis

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/facts"
	"github.com/sifty-works/sifty-server/internal/runner"
)

type Catalogue struct {
	Vacancies, FullText, NotExpired, CompanyKey, HasCompanyKey, PublishedOrSeen, OldestSeenFirst string
}

type Candidate struct{ Vacancy, Version int64 }

func Pending(ctx context.Context, database *db.DB, cat Catalogue, eligible string, args []any) ([]Candidate, error) {
	versions := make([]facts.WorkerVersion, len(Workers))
	for i, w := range Workers {
		versions[i] = facts.WorkerVersion{Worker: w.Name(), Version: w.Version()}
	}
	analysed, query := facts.AnalysedByAll(versions)
	query = append(query, time.Now().UTC().Format(time.RFC3339))
	query = append(query, args...)
	rows, err := database.QueryContext(ctx,
		`SELECT v.id, v.version FROM `+cat.Vacancies+`
		 WHERE `+cat.FullText+`
		 AND `+analysed+`
		 AND `+cat.NotExpired+`
		 AND `+eligible+`
		 ORDER BY `+cat.OldestSeenFirst, query...)
	if err != nil {
		return nil, fmt.Errorf("analysis: pending: %w", err)
	}
	defer rows.Close()
	var out []Candidate
	for rows.Next() {
		var c Candidate
		if err := rows.Scan(&c.Vacancy, &c.Version); err != nil {
			return nil, fmt.Errorf("analysis: pending: scan: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func Queue(ctx context.Context, database *db.DB, cat Catalogue, eligible string, args []any, r *runner.Runner) error {
	pending, err := Pending(ctx, database, cat, eligible, args)
	if err != nil {
		return err
	}
	subjects := make([]string, len(pending))
	for i, c := range pending {
		subjects[i] = Subject(c.Vacancy, c.Version)
	}
	return enqueueNew(r, Kind, subjects)
}

func enqueueNew(r *runner.Runner, kind string, subjects []string) error {
	active := map[string]bool{}
	for _, j := range r.Active(kind) {
		active[j.Subject] = true
	}
	for _, subject := range subjects {
		if active[subject] {
			continue
		}
		if _, err := r.Enqueue(runner.Spec{Kind: kind, Subject: subject}); err != nil {
			return fmt.Errorf("analysis: queue %s: %w", kind, err)
		}
	}
	return nil
}

type Roles struct {
	Of    func(host string) string
	Pairs func() []string
}

var HostRoles Roles

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func originOf(address, apply string) facts.Origin {
	host := hostOf(address)
	role := ""
	if HostRoles.Of != nil {
		role = HostRoles.Of(host)
	}
	if role == "ats" || role == "" && host != "" && host == hostOf(apply) {
		return facts.Employer
	}
	return facts.Aggregator
}
