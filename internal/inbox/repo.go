package inbox

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/facts"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
)

type repoRow struct {
	id             int64
	company        string
	title          string
	location       string
	publishedAt    string
	publishedBasis string
	unread         bool
	stage          string
	reason         string
	reasons        []string
	appliedAt      string
	appliedName    string
	expiresAt      string
	unlisted       bool
	fit            fit.Stored
}

const unreadSQL = `NOT EXISTS (SELECT 1 FROM vacancy_seen s WHERE s.vacancy=v.id AND s.account=?)`

const ownApplication = `FROM application WHERE vacancy=v.id AND profile IN (` + candidate.AccountProfileIDsSQL + `) ORDER BY applied_at DESC LIMIT 1`

const listCols = `v.id, v.company, v.title, v.location, v.published_at, v.published_basis,
    ` + unreadSQL + ` AS unread, COALESCE(d.reason,'') AS reason,
    (SELECT applied_at ` + ownApplication + `),
    (SELECT profile_name ` + ownApplication + `),
    v.expires_at, ` + catalog.VacancyUnlisted + `, ` + fit.Columns

func accountArgs(ctx context.Context) []any {
	account := server.Account(ctx)
	return []any{account, account, account}
}

const orderNewest = `ORDER BY published_at DESC, first_seen DESC, id DESC`

const orderDecided = `ORDER BY d.decided_at DESC, d.vacancy DESC`

func resolveProfile(ctx context.Context, database *db.DB, pid int64) (int64, error) {
	account := server.Account(ctx)
	if pid == 0 {
		return candidate.ActiveProfileID(ctx, database, account)
	}
	return candidate.OwnProfileID(ctx, database, account, pid)
}

func ResolveVacancy(ctx context.Context, database *db.DB, id int64) (int64, error) {
	realID, found, err := catalog.LiveVacancyID(ctx, database, id)
	if err != nil {
		return 0, fmt.Errorf("inbox: resolve vacancy: %w", err)
	}
	if !found {
		return 0, apperr.NotFound{Message: "Role not found."}
	}
	return realID, nil
}

type SourceCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

const notExpiredSQL = `(v.expires_at='' OR v.expires_at>?)`

func shownSQL(hideUnlisted bool) string {
	if hideUnlisted {
		return notExpiredSQL + ` AND NOT ` + catalog.VacancyUnlisted
	}
	return notExpiredSQL
}

const remoteSQL = `(` +
	`instr(' '||lower(replace(replace(v.location,'-',' '),char(183),' '))||' ',' remote ')>0 OR ` +
	`instr(' '||lower(replace(replace(v.location,'-',' '),char(183),' '))||' ',' anywhere ')>0 OR ` +
	`instr(' '||lower(replace(replace(v.location,'-',' '),char(183),' '))||' ',' telecommute ')>0` +
	`)`

func leadershipClause() (string, []any) {
	mk := func(term string) string {
		norm := listing.FTSNorm(term)
		return `title: "` + strings.ReplaceAll(norm, `"`, `""`) + `"`
	}
	leadMatch := mk("lead")
	leadGenMatch := mk("lead generation")
	args := []any{mk("CTO"), mk("Head"), mk("Director"), mk("Manager"), leadMatch, leadGenMatch}
	sql := `(` +
		`v.id IN (` + catalog.VacanciesMatching + `) OR ` +
		`v.id IN (` + catalog.VacanciesMatching + `) OR ` +
		`v.id IN (` + catalog.VacanciesMatching + `) OR ` +
		`v.id IN (` + catalog.VacanciesMatching + `) OR ` +
		`(v.id IN (` + catalog.VacanciesMatching + `) AND ` +
		`v.id NOT IN (` + catalog.VacanciesMatching + `))` +
		`)`
	return sql, args
}

func filterClauses(now time.Time, f Filters, skipSources bool) ([]string, []any) {
	var parts []string
	var args []any

	if f.Published != 0 {
		cutoff := now.AddDate(0, 0, -f.Published).UTC().Format(time.RFC3339)
		parts = append(parts, "(v.published_at='' OR v.published_at>=?)")
		args = append(args, cutoff)
	}

	if f.Remote {
		parts = append(parts, remoteSQL)
	}

	if f.Leadership {
		lSQL, lArgs := leadershipClause()
		parts = append(parts, lSQL)
		args = append(args, lArgs...)
	}

	if !skipSources && len(f.Sources) > 0 {
		sourceSQL, sourceArgs := catalog.VacancyHasSource(f.Sources)
		parts = append(parts, sourceSQL)
		args = append(args, sourceArgs...)
	}

	if f.Unread {
		parts = append(parts, unreadSQL)
		args = append(args, f.account)
	}

	if b, bArgs := fit.Buckets(f.Fit, f.inputs); b != "" {
		parts = append(parts, b)
		args = append(args, bArgs...)
	}

	return parts, args
}

func scopeClause(now time.Time, profileID int64, stage, q string, vis candidate.Filter, f Filters, skipSources bool) (join, where string, args []any) {
	isInbox := stage == "inbox"
	low := strings.ToLower(strings.TrimSpace(q))

	if isInbox {
		join = `LEFT JOIN decision d ON d.vacancy=v.id AND d.profile=? ` + fit.Join
		where = `d.vacancy IS NULL AND ` + notExcludedFor
		args = []any{profileID, profileID, profileID}
		if vis.SQL != "" {
			where += ` AND (` + vis.SQL + `)`
			args = append(args, vis.Args...)
		}
	} else {
		join = `JOIN decision d ON d.vacancy=v.id AND d.profile=? AND d.stage=? ` + fit.Join
		where = notExcludedFor
		args = []any{profileID, stage, profileID, profileID}
	}

	if low != "" {
		if len([]rune(q)) >= 3 {
			normQ := strings.TrimSpace(listing.FTSNorm(q))
			if normQ != "" {
				where += ` AND (instr(lower(v.title),?)>0 OR instr(lower(v.company),?)>0 OR instr(lower(v.tags),?)>0 OR v.id IN (` + catalog.VacanciesMatching + `))`
				args = append(args, low, low, low, `text: "`+strings.ReplaceAll(normQ, `"`, `""`)+`"`)
			} else {
				where += ` AND (instr(lower(v.title),?)>0 OR instr(lower(v.company),?)>0 OR instr(lower(v.tags),?)>0)`
				args = append(args, low, low, low)
			}
		} else {
			where += ` AND (instr(lower(v.title),?)>0 OR instr(lower(v.company),?)>0 OR instr(lower(v.tags),?)>0)`
			args = append(args, low, low, low)
		}
	}

	fParts, fArgs := filterClauses(now, f, skipSources)
	for _, p := range fParts {
		where += ` AND ` + p
	}
	args = append(args, fArgs...)

	if stage != "applied" {
		where += ` AND ` + shownSQL(!f.IncludeUnlisted && (isInbox || stage == "shortlist"))
		args = append(args, now.UTC().Format(time.RFC3339))
	}

	return join, where, args
}

func sourceCounts(ctx context.Context, database *db.DB, now time.Time, profileID int64, stage, q string, vis candidate.Filter, f Filters) ([]SourceCount, error) {
	join, where, args := scopeClause(now, profileID, stage, q, vis, f, true)
	own, ownArgs := catalog.OwnSource(server.Account(ctx))

	rows, err := database.QueryContext(ctx, `
		SELECT vs.source, COUNT(DISTINCT v.id)
		FROM `+catalog.Vacancies+`
		`+join+`
		`+catalog.JoinSourcesAsVS+`
		WHERE `+where+` AND `+own+`
		GROUP BY vs.source
		ORDER BY vs.source`,
		append(args, ownArgs...)...,
	)
	if err != nil {
		return nil, fmt.Errorf("inbox: source counts: %w", err)
	}
	defer rows.Close()
	var out []SourceCount
	for rows.Next() {
		var sc SourceCount
		if err := rows.Scan(&sc.Name, &sc.Count); err != nil {
			return nil, fmt.Errorf("inbox: source counts scan: %w", err)
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func stageCounts(ctx context.Context, database *db.DB, now time.Time, profileID int64, vis candidate.Filter, includeUnlisted bool) (map[string]int, error) {
	out := map[string]int{}
	nowStr := now.UTC().Format(time.RFC3339)

	decidedRows, err := database.QueryContext(ctx, `
		SELECT d.stage, COUNT(*)
		FROM `+catalog.Vacancies+`
		JOIN decision d ON d.vacancy=v.id AND d.profile=?
		WHERE `+notExcludedFor+` AND (d.stage='applied' OR (d.stage='dismissed' AND `+shownSQL(false)+`) OR (d.stage='shortlist' AND `+shownSQL(!includeUnlisted)+`))
		GROUP BY d.stage`,
		profileID, profileID, nowStr, nowStr)
	if err != nil {
		return nil, fmt.Errorf("inbox: counts decided: %w", err)
	}
	defer decidedRows.Close()
	for decidedRows.Next() {
		var s string
		var n int
		if err := decidedRows.Scan(&s, &n); err != nil {
			return nil, fmt.Errorf("inbox: counts scan: %w", err)
		}
		out[s] = n
	}
	if err := decidedRows.Err(); err != nil {
		return nil, fmt.Errorf("inbox: counts decided: %w", err)
	}

	y, mo, d := now.Local().Date()
	midnight := time.Date(y, mo, d, 0, 0, 0, 0, time.Local).UTC().Format(time.RFC3339)
	inboxArgs := append([]any{midnight, profileID, profileID}, vis.Args...)
	inboxArgs = append(inboxArgs, nowStr)
	var inboxCount, newToday int
	if err := database.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(v.first_seen >= ?), 0)
		FROM `+catalog.Vacancies+`
		LEFT JOIN decision d ON d.vacancy=v.id AND d.profile=?
		WHERE d.vacancy IS NULL AND `+notExcludedFor+` AND (`+vis.SQL+`) AND `+shownSQL(!includeUnlisted),
		inboxArgs...).Scan(&inboxCount, &newToday); err != nil {
		return nil, fmt.Errorf("inbox: counts inbox: %w", err)
	}
	out["inbox"] = inboxCount
	out["newToday"] = newToday

	return out, nil
}

type profileFilter struct {
	id  int64
	vis candidate.Filter
}

func reachCounts(ctx context.Context, database *db.DB, now time.Time, profileID int64, clauses []candidate.Filter, sums []string, profiles []profileFilter, dest []any) error {
	args := []any{profileID}
	cols := ""
	for i, c := range clauses {
		cols += fmt.Sprintf(", %s AS c%d", c.SQL, i)
		args = append(args, c.Args...)
	}
	seen, seenArgs := catalog.SeenBy(server.Account(ctx))
	args = append(append(args, now.UTC().Format(time.RFC3339)), seenArgs...)
	sees := make([]string, len(profiles))
	for i, p := range profiles {
		sees[i] = `((` + p.vis.SQL + `) AND ` + notExcludedFor + `)`
		args = append(args, p.id)
	}
	query := `WITH t AS MATERIALIZED (SELECT v.id, v.title, v.company, v.identity, v.apply_url, ` + notExcludedFor + ` AS ok` + cols +
		` FROM ` + catalog.Vacancies + ` WHERE ` + notExpiredSQL + ` AND ` + seen + `) SELECT COUNT(*), COALESCE(SUM(NOT (` + strings.Join(sees, ` OR `) + `)),0)`
	for _, sum := range sums {
		query += `, COALESCE(SUM(` + sum + ` AND v.ok),0)`
	}
	if err := database.QueryRowContext(ctx, query+` FROM t v`, args...).Scan(dest...); err != nil {
		return fmt.Errorf("inbox: reach counts: %w", err)
	}
	return nil
}

func countRows(ctx context.Context, database *db.DB, now time.Time, profileID int64, stage, q string, vis candidate.Filter, f Filters) (int, error) {
	join, where, args := scopeClause(now, profileID, stage, q, vis, f, false)
	var n int
	if err := database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM `+catalog.Vacancies+` `+join+` WHERE `+where, args...).Scan(&n); err != nil {
		return 0, fmt.Errorf("inbox: count matching: %w", err)
	}
	return n, nil
}

func listRows(ctx context.Context, database *db.DB, now time.Time, profileID int64, stage, q, sort string, vis candidate.Filter, f Filters, limit, offset int) ([]repoRow, error) {
	join, where, args := scopeClause(now, profileID, stage, q, vis, f, false)
	order := orderDecided
	switch {
	case stage != "inbox" && stage != "shortlist":
	case sort == "newest":
		order = orderNewest
	default:
		order = fit.OrderBestFit
		args = append(args, f.inputs)
	}

	sqlRows, err := database.QueryContext(ctx,
		`SELECT `+listCols+` FROM `+catalog.Vacancies+` `+join+` WHERE `+where+` `+order+` LIMIT ? OFFSET ?`,
		append(append(accountArgs(ctx), args...), limit, offset)...)
	if err != nil {
		return nil, fmt.Errorf("inbox: list: %w", err)
	}
	return scanListRows(stage, sqlRows)
}

func scanListRows(stage string, sqlRows *sql.Rows) ([]repoRow, error) {
	defer sqlRows.Close()
	var out []repoRow
	for sqlRows.Next() {
		var row repoRow
		var unread int64
		var appliedAt, appliedName sql.NullString
		dest := append([]any{
			&row.id, &row.company, &row.title, &row.location,
			&row.publishedAt, &row.publishedBasis,
			&unread, &row.reason,
			&appliedAt, &appliedName, &row.expiresAt, &row.unlisted}, row.fit.Dest()...)
		if stage == "" {
			dest = append(dest, &row.stage)
		}
		if err := sqlRows.Scan(dest...); err != nil {
			return nil, fmt.Errorf("inbox: scan: %w", err)
		}
		row.unread = unread != 0
		if stage != "" {
			row.stage = stage
		}
		row.appliedAt = appliedAt.String
		row.appliedName = appliedName.String
		out = append(out, row)
	}
	return out, sqlRows.Err()
}

type viewData struct {
	url       string
	applyURL  string
	employer  string
	note      string
	search    string
	searchErr string
	onFill    bool
	textState string
	body      []byte
	sources   []string
}

func loadVacancyFull(ctx context.Context, database *db.DB, profileID, vacancyID int64) (stage string, row repoRow, vd viewData, err error) {
	var unread int64
	var appliedAt, appliedName, reasonsJSON sql.NullString
	err = database.QueryRowContext(ctx, `
		SELECT COALESCE(d.stage,'inbox'),
		       v.id, v.company, v.title, v.location, v.published_at, v.published_basis,
		       `+unreadSQL+` AS unread, COALESCE(d.reason,'') AS reason, d.reasons,
		       (SELECT applied_at `+ownApplication+`),
		       (SELECT profile_name `+ownApplication+`),
		       v.expires_at, `+catalog.VacancyUnlisted+`,
		       v.url, v.apply_url, v.text_state, v.body,
		       COALESCE(d.stage='applied', 0) AND EXISTS (SELECT 1 FROM application WHERE vacancy=v.id AND profile=d.profile AND on_fill=1),
		       `+fit.Columns+`
		FROM `+catalog.Vacancies+` LEFT JOIN decision d ON d.vacancy=v.id AND d.profile=? `+fit.Join+`
		WHERE v.id=? AND `+notExcludedFor,
		append(accountArgs(ctx), profileID, profileID, vacancyID, profileID)...).Scan(append([]any{
		&stage,
		&row.id, &row.company, &row.title, &row.location, &row.publishedAt, &row.publishedBasis,
		&unread, &row.reason, &reasonsJSON,
		&appliedAt, &appliedName,
		&row.expiresAt, &row.unlisted,
		&vd.url, &vd.applyURL, &vd.textState, &vd.body, &vd.onFill}, row.fit.Dest()...)...)
	if err == sql.ErrNoRows {
		return "", repoRow{}, viewData{}, apperr.NotFound{Message: "Role not found."}
	}
	if err != nil {
		return "", repoRow{}, viewData{}, fmt.Errorf("inbox: vacancy full: %w", err)
	}
	vd.search, vd.searchErr, err = runner.Latest(ctx, database, "locate", runner.JobSubject(server.Account(ctx), vacancyID))
	if err != nil {
		return "", repoRow{}, viewData{}, err
	}
	row.unread = unread != 0
	row.stage = stage
	row.appliedAt = appliedAt.String
	row.appliedName = appliedName.String
	if row.reasons, err = parseReasons(reasonsJSON); err != nil {
		return "", repoRow{}, viewData{}, err
	}

	if vd.sources, err = catalog.VacancySources(ctx, database, server.Account(ctx), vacancyID); err != nil {
		return "", repoRow{}, viewData{}, err
	}
	return stage, row, vd, nil
}

type companyRoles struct {
	open    []repoRow
	history []historyRow
}

type historyRow struct {
	id                   int64
	title, stage, reason string
	reasons              []string
	decidedAt            string
}

func parseReasons(stored sql.NullString) ([]string, error) {
	var out []string
	if stored.Valid {
		if err := json.Unmarshal([]byte(stored.String), &out); err != nil {
			return nil, fmt.Errorf("inbox: stored reasons: %w", err)
		}
	}
	return out, nil
}

const companyLimit = 5

func queryCompany(ctx context.Context, database *db.DB, now time.Time, profileID, vacancyID int64, company string,
	vis candidate.Filter, inputs int64) (companyRoles, error) {

	var out companyRoles
	cond, condArgs := sameCompany(vacancyID, company)
	if cond == "" {
		return out, nil
	}
	same := ` ` + cond + ` AND ` + notExcludedFor
	sameArgs := append(condArgs, profileID)

	visible := ""
	var visArgs []any
	if vis.SQL != "" {
		visible, visArgs = ` AND (`+vis.SQL+`)`, vis.Args
	}
	args := append(append(accountArgs(ctx), profileID, profileID), sameArgs...)
	args = append(args, now.UTC().Format(time.RFC3339))
	args = append(args, visArgs...)
	args = append(args, inputs, companyLimit)
	rows, err := database.QueryContext(ctx,
		`SELECT `+listCols+`, COALESCE(d.stage,'inbox')
		FROM `+catalog.Vacancies+` LEFT JOIN decision d ON d.vacancy=v.id AND d.profile=? `+fit.Join+`
		WHERE`+same+` AND `+shownSQL(true)+` AND (d.stage='shortlist' OR (d.vacancy IS NULL`+visible+`))
		`+fit.OrderBestFit+` LIMIT ?`, args...)
	if err != nil {
		return out, fmt.Errorf("inbox: company roles: %w", err)
	}
	if out.open, err = scanListRows("", rows); err != nil {
		return out, err
	}

	hrows, err := database.QueryContext(ctx,
		`SELECT v.id, v.title, d.stage, d.reason, d.reasons, d.decided_at
		FROM `+catalog.Vacancies+` JOIN decision d ON d.vacancy=v.id AND d.profile=? AND d.stage IN ('dismissed','applied')
		WHERE`+same+` ORDER BY d.decided_at DESC, v.id DESC LIMIT ?`,
		append(append([]any{profileID}, sameArgs...), companyLimit)...)
	if err != nil {
		return out, fmt.Errorf("inbox: company history: %w", err)
	}
	defer hrows.Close()
	for hrows.Next() {
		var h historyRow
		var stored sql.NullString
		if err := hrows.Scan(&h.id, &h.title, &h.stage, &h.reason, &stored, &h.decidedAt); err != nil {
			return out, fmt.Errorf("inbox: company history scan: %w", err)
		}
		var err error
		if h.reasons, err = parseReasons(stored); err != nil {
			return out, err
		}
		out.history = append(out.history, h)
	}
	return out, hrows.Err()
}

type Held struct {
	Profile   int64
	Stage     string
	DecidedAt string
}

func HoldingProfiles(ctx context.Context, database *db.DB, now time.Time, vacancyID int64) ([]Held, error) {
	ids, err := candidate.AccountProfileIDs(ctx, database, server.Account(ctx))
	if err != nil {
		return nil, fmt.Errorf("inbox: account profiles: %w", err)
	}
	var held []Held
	for _, id := range ids {
		stage, decidedAt := "inbox", ""
		if err := database.QueryRowContext(ctx, `SELECT stage, decided_at FROM decision WHERE profile=? AND vacancy=?`, id, vacancyID).Scan(&stage, &decidedAt); err != nil && err != sql.ErrNoRows {
			return nil, fmt.Errorf("inbox: decision: %w", err)
		}
		var vis candidate.Filter
		if stage == "inbox" {
			if vis, err = visibleIDs(ctx, database, id); err != nil {
				return nil, err
			}
		}
		join, where, args := scopeClause(now, id, stage, "", vis, Filters{IncludeUnlisted: true}, false)
		var n int
		if err := database.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+catalog.Vacancies+` `+join+` WHERE `+where+` AND v.id=?`, append(args, vacancyID)...).Scan(&n); err != nil {
			return nil, fmt.Errorf("inbox: holds vacancy: %w", err)
		}
		if n > 0 {
			held = append(held, Held{id, stage, decidedAt})
		}
	}
	return held, nil
}

func Holding(ctx context.Context, database *db.DB, now time.Time, id int64) (string, int64, bool, error) {
	held, err := HoldingProfiles(ctx, database, now, id)
	if err != nil || len(held) == 0 {
		return "", 0, false, err
	}
	list, profile, latest := "Inbox", int64(0), ""
	for _, h := range held {
		if h.DecidedAt > latest {
			list, profile, latest = strings.ToUpper(h.Stage[:1])+h.Stage[1:], h.Profile, h.DecidedAt
		}
	}
	return list, profile, true, nil
}

type Shortlisted struct {
	ID             int64
	Title, Company string
}

func ShortlistedVacancies(ctx context.Context, database *db.DB, now time.Time) ([]Shortlisted, error) {
	ids, err := candidate.AccountProfileIDs(ctx, database, server.Account(ctx))
	if err != nil {
		return nil, fmt.Errorf("inbox: account profiles: %w", err)
	}
	var out []Shortlisted
	seen := map[int64]bool{}
	for _, id := range ids {
		join, where, args := scopeClause(now, id, "shortlist", "", candidate.Filter{}, Filters{IncludeUnlisted: true}, false)
		rows, err := database.QueryContext(ctx, `SELECT v.id, v.title, v.company FROM `+catalog.Vacancies+` `+join+` WHERE `+where+` ORDER BY v.id`, args...)
		if err != nil {
			return nil, fmt.Errorf("inbox: shortlisted: %w", err)
		}
		for rows.Next() {
			var s Shortlisted
			if err := rows.Scan(&s.ID, &s.Title, &s.Company); err != nil {
				rows.Close()
				return nil, fmt.Errorf("inbox: shortlisted: %w", err)
			}
			if !seen[s.ID] {
				seen[s.ID] = true
				out = append(out, s)
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, fmt.Errorf("inbox: shortlisted: %w", err)
		}
		rows.Close()
	}
	return out, nil
}

func sameCompany(vacancyID int64, company string) (string, []any) {
	key := normFor("company", company)
	if key == "" {
		return "", nil
	}
	return `v.id!=? AND v.identity>=? AND v.identity<?`, []any{vacancyID, key + "|", key + "}"}
}

func AppliedBefore(ctx context.Context, database *db.DB, vacancyID int64, company string) (bool, error) {
	cond, args := sameCompany(vacancyID, company)
	if cond == "" {
		return false, nil
	}
	var found bool
	err := database.QueryRowContext(ctx,
		`SELECT EXISTS (SELECT 1 FROM decision d JOIN `+catalog.Vacancies+` ON v.id=d.vacancy
		WHERE d.stage='applied' AND d.profile IN (`+candidate.AccountProfileIDsSQL+`) AND `+cond+`)`,
		append([]any{server.Account(ctx)}, args...)...).Scan(&found)
	if err != nil {
		return false, fmt.Errorf("inbox: applied before: %w", err)
	}
	return found, nil
}

func titleCounts(ctx context.Context, database *db.DB, now time.Time, word string) (out []RoleTitle, err error) {
	var raw string
	if err = database.QueryRowContext(ctx, `SELECT json_group_array(json_object('title', t, 'count', n)) FROM (SELECT MIN(v.title) AS t, COUNT(*) AS n FROM `+catalog.Vacancies+` WHERE `+notExpiredSQL+` AND instr(lower(v.title), ?) > 0 GROUP BY lower(v.title))`, now.UTC().Format(time.RFC3339), word).Scan(&raw); err != nil {
		return nil, fmt.Errorf("inbox: role titles: %w", err)
	}
	err = json.Unmarshal([]byte(raw), &out)
	return out, err
}

const maxWarningQuote = 300

func loadWarnings(ctx context.Context, database *db.DB, vacancyID int64, plain string) ([]Warning, error) {
	loaded, err := facts.Load(ctx, database, catalog.JoinCurrentVersion, vacancyID)
	if err != nil {
		return nil, fmt.Errorf("inbox: warnings: %w", err)
	}
	out := []Warning{}
	for _, f := range loaded[vacancyID].Facts {
		if f.Kind != facts.Warning {
			continue
		}
		start, end := f.Start, f.End
		if start < 0 || start >= end || end > len(plain) {
			continue
		}
		quote := []rune(plain[start:end])
		if len(quote) > maxWarningQuote {
			quote = append(quote[:maxWarningQuote-1], '…')
		}
		out = append(out, Warning{Kind: WarningKind(f.Value), Quote: string(quote)})
	}
	return out, nil
}

func visibleIDList(ctx context.Context, database *db.DB, base string, upTo int64, found candidate.Filter) (string, error) {
	var ids string
	if err := database.QueryRowContext(ctx,
		`SELECT json_group_array(value) FROM (SELECT value FROM json_each(?) UNION ALL SELECT v.id FROM `+catalog.Vacancies+` WHERE v.id <= ? AND `+found.SQL+`)`,
		append([]any{base, upTo}, found.Args...)...).Scan(&ids); err != nil {
		return "", fmt.Errorf("inbox: visibility: %w", err)
	}
	return ids, nil
}
