package inbox

import (
	"cmp"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/places"
	"github.com/sifty-works/sifty-server/internal/server"
)

type Filters struct {
	Published       int
	Remote          bool
	Leadership      bool
	Sources         []string
	Unread          bool
	Fit             []string
	IncludeUnlisted bool
	inputs          int64
	account         int64
}

type Stage string

const (
	StageInbox     Stage = "inbox"
	StageShortlist Stage = "shortlist"
	StageApplied   Stage = "applied"
	StageDismissed Stage = "dismissed"
)

type ConfirmDialog string

const ConfirmDelete ConfirmDialog = "delete"

type Row struct {
	ID           int64   `json:"id"`
	Company      string  `json:"company"`
	Title        string  `json:"title"`
	Location     string  `json:"location"`
	LocationFull string  `json:"locationFull,omitempty"`
	Published    string  `json:"published"`
	PublishedAt  string  `json:"publishedAt,omitempty"`
	Unread       bool    `json:"unread"`
	Stage        Stage   `json:"stage"`
	Reason       string  `json:"reason,omitempty"`
	Applied      string  `json:"applied,omitempty"`
	Expired      bool    `json:"expired,omitempty"`
	Unlisted     bool    `json:"unlisted,omitempty"`
	Fit          FitMark `json:"fit"`
}

type FitMark struct {
	Score            *int   `json:"score"`
	Bucket           string `json:"bucket"`
	Text             string `json:"text"`
	Dimmed           bool   `json:"dimmed"`
	RequirementsText string `json:"requirementsText"`
	BrokenMust       bool   `json:"brokenMust"`
}

type RequirementGroup struct {
	Label  string                `json:"label"`
	Skills []fit.SkillEntry      `json:"skills"`
	Items  []fit.RequirementLine `json:"items"`
}

type Band struct {
	Score            *int               `json:"score"`
	Bucket           string             `json:"bucket"`
	Text             string             `json:"text"`
	Tiles            []fit.Tile         `json:"tiles"`
	RequirementsText string             `json:"requirementsText"`
	Groups           []RequirementGroup `json:"groups"`
	ScoredOn         int                `json:"scoredOn"`
	ScoredOf         int                `json:"scoredOf"`
	Reasons          []string           `json:"reasons"`
	BrokenMust       bool               `json:"brokenMust"`
}

func reqText(state string, analysed, inAnalysisSet bool) string {
	switch {
	case state == fit.NoText:
		return "Full job description is unavailable"
	case analysed:
		return ""
	case inAnalysisSet:
		return "Analysing requirements…"
	}
	return "Not analysed yet"
}

func queryAnalysisSet(ctx context.Context, database *db.DB) (map[int64]bool, []int64, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT id, kind, subject FROM job WHERE kind IN ('analyze_vacancy','shortlist_check') AND state IN ('queued','running')
		 ORDER BY (state='running') DESC, priority DESC, created ASC, id ASC`)
	if err != nil {
		return nil, nil, fmt.Errorf("inbox: analysis set: %w", err)
	}
	defer rows.Close()
	out := map[int64]bool{}
	var order []int64
	for rows.Next() {
		var id int64
		var kind, subject string
		if err := rows.Scan(&id, &kind, &subject); err != nil {
			return nil, nil, fmt.Errorf("inbox: analysis set: %w", err)
		}
		if kind == "shortlist_check" {
			order = append(order, id)
			continue
		}
		part, _, _ := strings.Cut(subject, "/")
		if vacancyID, err := strconv.ParseInt(part, 10, 64); err == nil {
			out[vacancyID] = true
		}
	}
	return out, order, rows.Close()
}

func fitMark(s fit.Stored, inputs int64, vacancyID int64, analysisSet map[int64]bool) FitMark {
	m := FitMark{Bucket: "Not scored", Text: fit.Texts[s.State.String], Dimmed: s.State.Valid && !s.Current(inputs)}
	if s.State.String == fit.Scored {
		n := int(s.Score.Int64)
		m.Score, m.Bucket = &n, fit.Bucket(n)
		m.Text = fmt.Sprintf("Fit %d: %s", n, m.Bucket)
		m.BrokenMust = s.Broken.Bool && !m.Dimmed
	}
	m.RequirementsText = reqText(s.State.String, s.Analysed.Bool, analysisSet[vacancyID])
	return m
}

func fitInputs(ctx context.Context, database *db.DB, profileID int64, r fit.Rules) (int64, error) {
	p, err := fit.LoadProfile(ctx, database, profileID, r)
	return p.Inputs, err
}

type Counts struct {
	Inbox     int `json:"inbox"`
	Shortlist int `json:"shortlist"`
	Applied   int `json:"applied"`
	Dismissed int `json:"dismissed"`
	Archive   int `json:"archive"`
	NewToday  int `json:"newToday"`
}

func toRow(rr repoRow, now time.Time, inputs int64, analysisSet map[int64]bool) Row {
	nowStr := now.UTC().Format(time.RFC3339)
	loc, full := "Location unstated", ""
	if rr.location != "" {
		loc, full = places.Short(strings.Split(rr.location, places.Separator))
	}
	return Row{
		ID:           rr.id,
		Company:      rr.company,
		Title:        rr.title,
		Location:     loc,
		LocationFull: full,
		Published:    publicationLine(rr.publishedAt, rr.publishedBasis, now),
		PublishedAt:  rr.publishedAt,
		Unread:       rr.unread,
		Stage:        Stage(rr.stage),
		Reason:       rr.reason,
		Applied:      appliedText(rr.appliedAt, rr.appliedName, rr.stage, now),
		Expired:      rr.expiresAt != "" && rr.expiresAt <= nowStr,
		Unlisted:     rr.unlisted,
		Fit:          fitMark(rr.fit, inputs, rr.id, analysisSet),
	}
}

func profileSearch(ctx context.Context, database *db.DB, profileID int64) (candidate.Profile, error) {
	account, err := candidate.ProfileAccount(ctx, database, profileID)
	if err != nil {
		return candidate.Profile{}, err
	}
	return candidate.ProfileSearch(ctx, database, account, profileID)
}

type visibleKey struct {
	database *db.DB
	profile  int64
}

type visibleIDsOf struct {
	query, mark, fingerprint, ids string
	upTo                          int64
}

var (
	visibleMu    sync.Mutex
	visibleCache = map[visibleKey]visibleIDsOf{}
)

func vacancyRows(ctx context.Context, database *db.DB, before int64) (int64, string, string, error) {
	var last int64
	var all, old string
	err := database.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(id), 0), COALESCE(group_concat(r, char(30)), ''), COALESCE(group_concat(CASE WHEN id <= ? THEN r END, char(30)), '')
		 FROM (SELECT id, id||char(31)||version||char(31)||title||char(31)||tags AS r FROM vacancy ORDER BY id)`, before).Scan(&last, &all, &old)
	a, o := sha256.Sum256([]byte(all)), sha256.Sum256([]byte(old))
	return last, string(a[:]), string(o[:]), err
}

func visibleIDs(ctx context.Context, database *db.DB, profileID int64) (candidate.Filter, error) {
	p, err := profileSearch(ctx, database, profileID)
	if err != nil {
		return candidate.Filter{}, err
	}
	vis := candidate.Visibility(p)
	query := vis.SQL + fmt.Sprint(vis.Args)
	var mark []byte
	if err := database.QueryRowContext(ctx, `SELECT block FROM vacancy_fts_data WHERE id = 10`).Scan(&mark); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return candidate.Filter{}, fmt.Errorf("inbox: visibility: %w", err)
	}
	key := visibleKey{database, profileID}
	visibleMu.Lock()
	hit, ok := visibleCache[key]
	visibleMu.Unlock()
	if same := ok && hit.query == query; !same || hit.mark != string(mark) {
		upTo, fingerprint, before, err := vacancyRows(ctx, database, hit.upTo)
		if err != nil {
			return candidate.Filter{}, fmt.Errorf("inbox: visibility: %w", err)
		}
		after, base := int64(0), "[]"
		if same && before == hit.fingerprint {
			after, base = hit.upTo, hit.ids
		}
		found := candidate.VisibilityAfter(p, after)
		hit = visibleIDsOf{query, string(mark), fingerprint, "", upTo}
		if err := database.QueryRowContext(ctx,
			`SELECT json_group_array(value) FROM (SELECT value FROM json_each(?) UNION ALL SELECT v.id FROM vacancy v WHERE v.id <= ? AND `+found.SQL+`)`,
			append([]any{base, upTo}, found.Args...)...).Scan(&hit.ids); err != nil {
			return candidate.Filter{}, fmt.Errorf("inbox: visibility: %w", err)
		}
		visibleMu.Lock()
		visibleCache[key] = hit
		visibleMu.Unlock()
	}
	return candidate.Filter{SQL: `v.id IN (SELECT value FROM json_each(?))`, Args: []any{hit.ids}}, nil
}

func profileReach(ctx context.Context, database *db.DB, now time.Time, account, profileID int64) (ReachResp, error) {
	own, err := candidate.ProfileSearch(ctx, database, account, profileID)
	if err != nil {
		return ReachResp{}, err
	}
	ids, err := fit.ProfileIDs(ctx, database)
	if err != nil {
		return ReachResp{}, err
	}
	var clauses []candidate.Filter
	at := map[string]int{}
	column := func(clause func(string) (string, []any)) func(string) (string, []any) {
		return func(term string) (string, []any) {
			sql, args := clause(term)
			i, ok := at[sql+fmt.Sprint(args)]
			if !ok {
				i = len(clauses)
				at[sql+fmt.Sprint(args)] = i
				clauses = append(clauses, candidate.Filter{SQL: sql, Args: args})
			}
			return fmt.Sprintf("v.c%d", i), nil
		}
	}
	roleClause, termClause := candidate.Clauses(0)
	role, term := column(roleClause), column(termClause)
	profiles := make([]profileFilter, len(ids))
	for i, id := range ids {
		p, err := profileSearch(ctx, database, id)
		if err != nil {
			return ReachResp{}, err
		}
		profiles[i] = profileFilter{id, candidate.VisibilityWith(p, role, term)}
	}
	var resp ReachResp
	dest := []any{&resp.Total, &resp.Unseen}
	var sums []string
	pairs := func(list []string, ref func(string) (string, []any)) []TermCount {
		out := make([]TermCount, 0, len(list))
		for _, t := range list {
			if t = strings.TrimSpace(t); t != "" {
				sum, _ := ref(t)
				sums = append(sums, sum)
				out = append(out, TermCount{Term: t})
				dest = append(dest, &out[len(out)-1].Count)
			}
		}
		return out
	}
	resp.Roles, resp.Keywords, resp.AllOf = pairs(own.TargetRoles, role), pairs(own.Keywords, term), pairs(own.AllOf, term)
	return resp, reachCounts(ctx, database, now, profileID, clauses, sums, profiles, dest)
}

func buildCounts(cm map[string]int) Counts {
	return Counts{
		Inbox:     cm["inbox"],
		Shortlist: cm["shortlist"],
		Applied:   cm["applied"],
		Dismissed: cm["dismissed"],
		Archive:   cm["applied"] + cm["dismissed"],
		NewToday:  cm["newToday"],
	}
}

func loadCounts(ctx context.Context, database *db.DB, now time.Time, profileID int64) (Counts, error) {
	vis, err := visibleIDs(ctx, database, profileID)
	if err != nil {
		return Counts{}, err
	}
	cm, err := stageCounts(ctx, database, now, profileID, vis, false)
	if err != nil {
		return Counts{}, err
	}
	return buildCounts(cm), nil
}

func rowAndCounts(ctx context.Context, database *db.DB, now func() time.Time, profileID, vacancyID int64, includeUnlisted bool, r fit.Rules) (Row, Counts, error) {
	vis, err := visibleIDs(ctx, database, profileID)
	if err != nil {
		return Row{}, Counts{}, err
	}
	_, row, _, err := loadVacancyFull(ctx, database, profileID, vacancyID)
	if err != nil {
		return Row{}, Counts{}, err
	}
	t := now()
	cm, err := stageCounts(ctx, database, t, profileID, vis, includeUnlisted)
	if err != nil {
		return Row{}, Counts{}, err
	}
	rs, _, err := queryAnalysisSet(ctx, database)
	if err != nil {
		return Row{}, Counts{}, err
	}
	inputs, err := fitInputs(ctx, database, profileID, r)
	if err != nil {
		return Row{}, Counts{}, err
	}
	return toRow(row, t, inputs, rs), buildCounts(cm), nil
}

func list(ctx context.Context, database *db.DB, now func() time.Time, profileID int64, stage, q, sort string, f Filters, limit, offset int, r fit.Rules) ([]Row, Counts, []SourceCount, int, int, error) {
	vis, err := visibleIDs(ctx, database, profileID)
	if err != nil {
		return nil, Counts{}, nil, 0, 0, err
	}
	f.account = server.Account(ctx)
	f.inputs, err = fitInputs(ctx, database, profileID, r)
	if err != nil {
		return nil, Counts{}, nil, 0, 0, err
	}
	t := now()
	cm, err := stageCounts(ctx, database, t, profileID, vis, f.IncludeUnlisted)
	if err != nil {
		return nil, Counts{}, nil, 0, 0, err
	}
	srcCounts, err := sourceCounts(ctx, database, t, profileID, stage, q, vis, f)
	if err != nil {
		return nil, Counts{}, nil, 0, 0, err
	}
	rs, _, err := queryAnalysisSet(ctx, database)
	if err != nil {
		return nil, Counts{}, nil, 0, 0, err
	}
	raw, err := listRows(ctx, database, t, profileID, stage, q, sort, vis, f, limit, offset)
	if err != nil {
		return nil, Counts{}, nil, 0, 0, err
	}
	matching, err := countRows(ctx, database, t, profileID, stage, q, vis, f)
	if err != nil {
		return nil, Counts{}, nil, 0, 0, err
	}
	rows := make([]Row, len(raw))
	for i, rr := range raw {
		rows[i] = toRow(rr, t, f.inputs, rs)
	}
	total := cm[stage]
	return rows, buildCounts(cm), srcCounts, total, matching, nil
}

func applyDecision(ctx context.Context, database *db.DB, now func() time.Time, enqueue func(kind, subject string) (int64, error),
	vacancyID, profileID int64, from, to, reason string, reasons []string, outcome string, includeUnlisted bool, r fit.Rules) (Row, Counts, error) {

	var currentStage, company string
	var unlisted bool
	err := database.QueryRowContext(ctx,
		`SELECT COALESCE(d.stage,'inbox'), `+unlistedSQL+`, v.company FROM vacancy v LEFT JOIN decision d ON d.vacancy=v.id AND d.profile=? WHERE v.id=?`,
		profileID, vacancyID).Scan(&currentStage, &unlisted, &company)
	if err == sql.ErrNoRows {
		return Row{}, Counts{}, apperr.NotFound{Message: "Role not found."}
	}
	if err != nil {
		return Row{}, Counts{}, fmt.Errorf("inbox: decision: load stage: %w", err)
	}

	if from != currentStage {
		return Row{}, Counts{}, apperr.Conflict{
			Message: fmt.Sprintf("job %d changed while this outcome was being saved; reload and try again", vacancyID),
		}
	}

	if from == "inbox" && to == string(StageShortlist) && unlisted {
		return Row{}, Counts{}, apperr.Conflict{Message: notSelectable}
	}

	if from == to {
		if _, err := database.ExecContext(ctx, `UPDATE application SET on_fill=0 WHERE vacancy=? AND profile=? AND ?`, vacancyID, profileID, to == "applied"); err != nil {
			return Row{}, Counts{}, fmt.Errorf("inbox: decision: confirm: %w", err)
		}
		return rowAndCounts(ctx, database, now, profileID, vacancyID, includeUnlisted, r)
	}

	if err := validateMove(from, to, reason); err != nil {
		return Row{}, Counts{}, err
	}
	if len(reasons) > 0 {
		if err := validateReasons(from, reasons); err != nil {
			return Row{}, Counts{}, err
		}
	}

	p, perr := fit.LoadProfile(ctx, database, profileID, r)
	if perr != nil {
		return Row{}, Counts{}, perr
	}
	var signals []string
	if to == "dismissed" {
		v, _, _, ok, verr := fit.LoadVacancy(ctx, database, vacancyID)
		if verr != nil {
			slog.WarnContext(ctx, "inbox: decision: signals: LoadVacancy failed", "err", verr)
		} else if ok {
			f := fit.Score(p.View, v, r)
			signals = computeSignalNames(ctx, database, profileID, vacancyID, company, f.Failed())
		}
	}

	nowStr := now().UTC().Format(time.RFC3339)
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return Row{}, Counts{}, fmt.Errorf("inbox: decision: begin tx: %w", err)
	}
	defer tx.Rollback()

	switch to {
	case "inbox":
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM decision WHERE profile=? AND vacancy=?`, profileID, vacancyID); err != nil {
			return Row{}, Counts{}, fmt.Errorf("inbox: decision: delete: %w", err)
		}
	default:
		var reasonsVal, signalsVal any
		if len(reasons) > 0 {
			b, _ := json.Marshal(reasons)
			reasonsVal = string(b)
		}
		if len(signals) > 0 {
			b, _ := json.Marshal(signals)
			signalsVal = string(b)
		}
		var outcomeVal any
		if outcome != "" {
			outcomeVal = outcome
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO decision (profile, vacancy, stage, reason, reasons, signals, outcome, decided_at) VALUES (?,?,?,?,?,?,?,?)`,
			profileID, vacancyID, to, reason, reasonsVal, signalsVal, outcomeVal, nowStr); err != nil {
			return Row{}, Counts{}, fmt.Errorf("inbox: decision: upsert: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM application WHERE vacancy=? AND profile=? AND on_fill=1 AND ?`, vacancyID, profileID, from == "applied"); err != nil {
			return Row{}, Counts{}, fmt.Errorf("inbox: decision: erase fill: %w", err)
		}
		if to == "applied" {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO application (vacancy, applied_at, profile, profile_name) SELECT ?,?,id,json_extract(data,'$.name') FROM profile WHERE id=?`,
				vacancyID, nowStr, profileID); err != nil {
				return Row{}, Counts{}, fmt.Errorf("inbox: decision: application: %w", err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return Row{}, Counts{}, fmt.Errorf("inbox: decision: commit: %w", err)
	}
	if to == string(StageShortlist) && !unlisted {
		loadCheck(ctx, database, enqueue, profileID, vacancyID, to, true)
		if enqueue != nil {
			enqueue("locate", strconv.FormatInt(vacancyID, 10))
		}
	}
	return rowAndCounts(ctx, database, now, profileID, vacancyID, includeUnlisted, r)
}

func validateReasons(from string, reasons []string) error {
	for _, code := range reasons {
		found := false
		for _, r := range Reasons {
			if r.Code == code {
				found = true
				if len(r.From) == 0 {
					return apperr.Invalid{Message: "legacy reason codes are not accepted in the reasons field"}
				}
				if !reasonFromStage(code, Stage(from)) {
					return apperr.Invalid{Message: "reason " + code + " is not valid for this stage"}
				}
				break
			}
		}
		if !found {
			return apperr.Invalid{Message: "unknown reason code: " + code}
		}
	}
	return nil
}

func validateMove(from, to, reason string) error {
	inv := apperr.Invalid{Message: "the role is no longer awaiting an application decision; reload and try again"}
	if reason != "" && to != "dismissed" {
		return inv
	}
	if reason != "" {
		var valid bool
		for _, r := range Reasons {
			if r.Code == reason && len(r.From) > 0 {
				valid = true
				if !reasonFromStage(reason, Stage(from)) {
					return apperr.Invalid{Message: "reason is not valid for this stage"}
				}
				break
			}
		}
		if !valid {
			for _, rc := range dismissReasons {
				if string(rc.Reason) == reason {
					valid = true
					break
				}
			}
		}
		if !valid {
			return apperr.Invalid{Message: "reason is not one of the available codes"}
		}
	}
	switch from + "→" + to {
	case "inbox→shortlist", "inbox→dismissed",
		"shortlist→inbox", "shortlist→dismissed",
		"shortlist→applied", "applied→shortlist", "dismissed→inbox", "dismissed→shortlist":
		return nil
	}
	return inv
}

func publicationLine(publishedAt, publishedBasis string, now time.Time) string {
	if publishedAt == "" {
		return "Publication date not reported"
	}
	t, err := time.Parse(time.RFC3339, publishedAt)
	if err != nil {
		return "Publication date not reported"
	}
	loc := now.Location()
	dateStr := t.In(loc).Format("2 Jan 2006")
	if publishedBasis != "" {
		return "Published " + dateStr + " · " + ageText(t, now)
	}
	return "Source date " + dateStr + " (unverified)"
}

func ageText(published, now time.Time) string {
	loc := now.Location()
	py, pm, pd := published.In(loc).Date()
	ny, nm, nd := now.In(loc).Date()
	pubDate := time.Date(py, pm, pd, 0, 0, 0, 0, loc)
	nowDate := time.Date(ny, nm, nd, 0, 0, 0, 0, loc)
	days := int(nowDate.Sub(pubDate).Hours() / 24)
	if days < 0 {
		days = 0
	}
	switch {
	case days == 0:
		return "today"
	case days == 1:
		return "1 day"
	case days < 14:
		return fmt.Sprintf("%d days", days)
	case days < 63:
		return fmt.Sprintf("%d weeks", days/7)
	default:
		return fmt.Sprintf("%d months", days/30)
	}
}

func appliedText(appliedAt, profileName, stage string, now time.Time) string {
	if appliedAt == "" {
		return ""
	}
	t, err := time.Parse(time.RFC3339, appliedAt)
	if err != nil {
		return ""
	}
	date := t.In(now.Location()).Format("2 Jan 2006")
	if stage == "applied" {
		return "Applied " + date
	}
	return "Applied " + date + " from " + profileName
}

func emptyText(rowCount int, stage string, hasFilters, admin bool) string {
	if rowCount > 0 {
		return ""
	}
	if hasFilters {
		return "No matching roles. Adjust your filters."
	}
	switch stage {
	case "shortlist":
		return "Nothing shortlisted yet — press Y in Inbox."
	case "applied":
		return "No applications yet."
	case "dismissed":
		return "No dismissed roles."
	}
	if !admin {
		return "Inbox zero. New roles arrive with the next collection."
	}
	return "Inbox zero. Collect more jobs in Settings → Sources."
}

type DismissReason string

type ReasonChoice struct {
	Label  string        `json:"label"`
	Reason DismissReason `json:"reason,omitempty"`
	To     Stage         `json:"to,omitempty"`
}

type Mark struct {
	Code   string `json:"code"`
	Label  string `json:"label"`
	Tip    string `json:"tip,omitempty"`
	Marked bool   `json:"marked,omitempty"`
	Why    string `json:"why,omitempty"`
}

type Action struct {
	Key      string         `json:"key"`
	Label    string         `json:"label"`
	To       Stage          `json:"to,omitempty"`
	URL      string         `json:"url,omitempty"`
	Via      string         `json:"via,omitempty"`
	Search   bool           `json:"search,omitempty"`
	Note     string         `json:"note,omitempty"`
	Disabled bool           `json:"disabled,omitempty"`
	Message  string         `json:"message,omitempty"`
	Confirm  ConfirmDialog  `json:"confirm,omitempty"`
	Reasons  []ReasonChoice `json:"reasons,omitempty"`
	Marks    []Mark         `json:"marks,omitempty"`
}

type ListingView struct {
	State string `json:"state"`
	HTML  string `json:"html"`
	Empty string `json:"empty,omitempty"`
}

type VacancySource struct {
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

type CompanyRole struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Fit      *int   `json:"fit"`
	Stage    Stage  `json:"stage"`
	Location string `json:"location"`
}

type CompanyDecision struct {
	ID       int64  `json:"id"`
	Title    string `json:"title"`
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
	Date     string `json:"date"`
}

type WarningKind string

type Warning struct {
	Kind  WarningKind `json:"kind"`
	Quote string      `json:"quote"`
}

type VacancyView struct {
	Row
	AlsoOpen []CompanyRole     `json:"also_open"`
	History  []CompanyDecision `json:"history"`
	Sources  []VacancySource   `json:"sources"`
	Original string            `json:"original"`
	Status   string            `json:"status,omitempty"`
	Actions  []Action          `json:"actions"`
	Warnings []Warning         `json:"warnings"`
	Listing  ListingView       `json:"listing"`
	Band     Band              `json:"band"`
	Check    *CheckView        `json:"check"`
}

func listingState(textState string) string {
	switch listing.TextState(textState) {
	case listing.TextFull:
		return "Full text"
	case listing.TextSummary:
		return "Listing summary only"
	case listing.TextBlocked:
		return "Blocked by site"
	case listing.TextRemoved:
		return "Text removed after 60 days unseen; it returns if the source shows the role again"
	}
	return "Not fetched"
}

func toVacancySource(src string, names map[string]string) VacancySource {
	name, srcURL := names[src], ""
	if u, err := url.Parse(src); err == nil && u.Host != "" {
		if name == "" {
			name = strings.TrimPrefix(strings.ToLower(u.Host), "www.")
		}
		if u.Scheme == "http" || u.Scheme == "https" {
			srcURL = src
		}
	}
	if name == "" {
		name = src
	}
	return VacancySource{Name: name, URL: srcURL}
}

func statusTextFromReasons(stage string, reasons []string, legacyReason string) string {
	if stage != "dismissed" {
		return ""
	}
	if len(reasons) > 0 {
		var labels []string
		for _, code := range reasons {
			if label := labelFor(code); label != "" {
				labels = append(labels, label)
			} else {
				labels = append(labels, code)
			}
		}
		if len(labels) > 0 {
			return "Dismissed — " + strings.Join(labels, ", ")
		}
	}
	if legacyReason != "" {
		if label := labelFor(legacyReason); label != "" {
			return "Dismissed — " + label
		}
		return "Dismissed — " + legacyReason
	}
	return "Dismissed"
}

func companyDismissals(ctx context.Context, database *db.DB, profileID, vacancyID int64, companyKey string) (int, error) {
	var n int
	err := database.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM decision d JOIN vacancy v ON v.id=d.vacancy
		 WHERE d.profile=? AND d.stage='dismissed' AND d.vacancy!=?
		 AND v.identity>=? AND v.identity<?
		 AND (d.reason='company' OR instr(d.reasons, '"company"') > 0)`,
		profileID, vacancyID, companyKey+"|", companyKey+"}").Scan(&n)
	return n, err
}

func computeSignalNames(ctx context.Context, database *db.DB, profileID, vacancyID int64, company string, fitSignals []fit.Signal) []string {
	var out []string
	for _, s := range fitSignals {
		out = append(out, s.Name)
	}
	if company != "" {
		key := normFor("company", company)
		if key != "" {
			n, err := companyDismissals(ctx, database, profileID, vacancyID, key)
			if err != nil {
				slog.WarnContext(ctx, "inbox: computeSignalNames: company count failed", "err", err)
			} else if n >= 2 {
				out = append(out, "company_seen_before")
			}
		}
	}
	return out
}

func computeMarks(ctx context.Context, database *db.DB, profileID, vacancyID int64, company string, signals []fit.Signal, stage Stage) []Mark {
	firedSignals := map[string]fit.Signal{}
	for _, s := range signals {
		firedSignals[s.Name] = s
	}
	var companyWhy string
	if company != "" {
		key := normFor("company", company)
		if key != "" {
			n, err := companyDismissals(ctx, database, profileID, vacancyID, key)
			if err != nil {
				slog.WarnContext(ctx, "inbox: computeMarks: company count failed", "err", err)
			} else if n >= 2 {
				companyWhy = "Dismissed this company before"
			}
		}
	}
	var out []Mark
	for _, r := range Reasons {
		if len(r.From) == 0 {
			continue
		}
		if !reasonFromStage(r.Code, stage) {
			continue
		}
		m := Mark{Code: r.Code, Label: r.Label, Tip: r.Tip}
		if r.Code == "company" {
			if companyWhy != "" {
				m.Marked = true
				m.Why = companyWhy
			}
		} else {
			for _, sig := range r.Signals {
				if s, ok := firedSignals[sig]; ok {
					m.Marked = true
					m.Why = s.Why
					break
				}
			}
		}
		out = append(out, m)
	}
	return out
}

func validApplyURL(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") && u.User == nil
}

var dismissReasons = []ReasonChoice{
	{Label: "Not interested", Reason: "not_interested"},
	{Label: "I don't qualify", Reason: "not_qualified"},
	{Label: "Closed or outdated", Reason: "closed"},
	{Label: "Already applied", To: StageApplied},
}

func shortlistDismissReasons() []ReasonChoice {
	var out []ReasonChoice
	for _, r := range Reasons {
		if len(r.From) == 0 {
			continue
		}
		for _, s := range r.From {
			if s == StageShortlist {
				out = append(out, ReasonChoice{Label: r.Label, Reason: DismissReason(r.Code)})
				break
			}
		}
	}
	return append(out, ReasonChoice{Label: "Already applied", To: StageApplied})
}

const notSelectable = "This role is no longer on the site, so it cannot be selected."

func stageActions(stage string, vd viewData, company string, unlisted bool) []Action {
	switch stage {
	case "inbox":
		out := make([]Action, 0, 3)
		if company != "" {
			out = append(out, Action{Key: "block", Label: "Block company"})
		}
		sel := Action{Key: "select", Label: "Select", To: StageShortlist}
		if unlisted {
			sel.Disabled, sel.Note = true, notSelectable
		}
		return append(out, Action{Key: "dismiss", Label: "Dismiss", To: StageDismissed}, sel)
	case "shortlist":
		out := []Action{
			{Key: "dismiss", Label: "Not for me", To: StageDismissed, Reasons: dismissReasons},
			buildApplyAction(vd),
			{Key: "applied", Label: "I've applied", To: StageApplied},
		}
		if company != "" {
			out = append(out, Action{Key: "block", Label: "Block company"})
		}
		return append(out, Action{Key: "delete", Label: "Delete role…", Confirm: ConfirmDelete})
	case "applied":
		out := []Action{{Key: "undo", Label: "Undo", To: StageShortlist}}
		if vd.onFill {
			out = append(out, buildApplyAction(vd))
		}
		return append(out, Action{Key: "delete", Label: "Delete role…", Confirm: ConfirmDelete})
	case "dismissed":
		return []Action{
			{Key: "restore", Label: "Restore to Inbox", To: StageInbox},
			{Key: "delete", Label: "Delete role…", Confirm: ConfirmDelete},
		}
	}
	return []Action{}
}

func buildApplyAction(vd viewData) Action {
	a := Action{Key: "apply", Label: "Open employer site"}
	switch {
	case vd.employer != "":
		a.Via = "via employer site"
	case vd.searching:
		a.Via = "searching…"
	default:
		a.Via, a.Search = "search for employer site", true
		a.Note = vd.note
	}
	for _, u := range []string{vd.employer, vd.applyURL, vd.url} {
		if validApplyURL(u) {
			a.URL = u
			return a
		}
	}
	a.Message = "No valid employer or original listing URL is available. The role does not move."
	return a
}

func vacancyView(ctx context.Context, database *db.DB, now func() time.Time, enqueue func(kind, subject string) (int64, error), page func(ctx context.Context, database *db.DB, vacancyID int64) (string, string, error),
	vacancyID, profileID int64, sourceNames map[string]string, r fit.Rules, flagEnabled func(context.Context, int64) bool) (VacancyView, error) {

	t := now()
	stage, row, vd, err := loadVacancyFull(ctx, database, profileID, vacancyID)
	if err != nil {
		return VacancyView{}, err
	}

	if page != nil {
		if vd.employer, vd.note, err = page(ctx, database, vacancyID); err != nil {
			return VacancyView{}, err
		}
	}

	sources := make([]VacancySource, 0, len(vd.sources))
	for _, src := range vd.sources {
		sources = append(sources, toVacancySource(src, sourceNames))
	}

	html, err := catalog.Body(vd.body)
	if err != nil {
		return VacancyView{}, fmt.Errorf("inbox: view: body: %w", err)
	}
	lv := ListingView{State: listingState(vd.textState), HTML: html}
	if html == "" {
		lv.Empty = "A full description has not been retrieved. Open the original listing; missing text is not an empty job."
	}

	warnings, err := loadWarnings(ctx, database, vacancyID, listing.PlainText(html))
	if err != nil {
		return VacancyView{}, err
	}

	inputs, err := fitInputs(ctx, database, profileID, r)
	if err != nil {
		return VacancyView{}, err
	}

	f, err := fit.Band(ctx, database, profileID, vacancyID, r)
	if err != nil {
		return VacancyView{}, err
	}
	cs, err := loadCheck(ctx, database, enqueue, profileID, vacancyID, stage, false)
	if err != nil {
		return VacancyView{}, err
	}
	rs, queue, err := queryAnalysisSet(ctx, database)
	if err != nil {
		return VacancyView{}, err
	}
	groups := []RequirementGroup{}
	if f.ReqRead {
		for _, label := range []string{"Required", "Nice to have"} {
			g := RequirementGroup{Label: label, Skills: []fit.SkillEntry{}, Items: []fit.RequirementLine{}}
			for _, e := range f.Skills {
				if e.Required == (label == "Required") {
					g.Skills = append(g.Skills, e)
				}
			}
			for _, r := range f.Requirements {
				if (r.Level == "required") == (label == "Required") {
					g.Items = append(g.Items, r)
				}
			}
			if len(g.Skills)+len(g.Items) > 0 {
				groups = append(groups, g)
			}
		}
	}
	band := Band{
		Bucket: f.Bucket, Text: f.Text, Tiles: f.Tiles,
		RequirementsText: reqText(f.State, f.ReqRead, rs[vacancyID]),
		Groups:           groups,
		ScoredOn:         f.ScoredOn, ScoredOf: f.Of, Reasons: f.Reasons, BrokenMust: f.Broken,
	}
	if f.State == fit.Scored {
		band.Score, band.Text = &f.Score, fmt.Sprintf("Fit %d /100", f.Score)
	}
	apiRow := toRow(row, t, inputs, rs)
	actions := stageActions(stage, vd, apiRow.Company, apiRow.Unlisted)
	if !server.Admin(ctx) {
		actions = slices.DeleteFunc(actions, func(a Action) bool { return a.Key == "delete" })
	}
	if flagEnabled != nil && flagEnabled(ctx, server.Account(ctx)) {
		marks := computeMarks(ctx, database, profileID, vacancyID, row.company, f.Failed(), Stage(stage))
		for i := range actions {
			if actions[i].Key == "dismiss" {
				actions[i].Marks = marks
				actions[i].Reasons = shortlistDismissReasons()
				break
			}
		}
	}
	alsoOpen, history, err := companyBlock(ctx, database, t, profileID, vacancyID, row.company, inputs, rs)
	if err != nil {
		return VacancyView{}, err
	}
	return VacancyView{
		Row:      apiRow,
		AlsoOpen: alsoOpen,
		History:  history,
		Sources:  sources,
		Original: vd.url,
		Status:   statusTextFromReasons(stage, row.reasons, row.reason),
		Actions:  actions,
		Warnings: warnings,
		Listing:  lv,
		Band:     band,
		Check:    cs.view(f.Open(), queue, t),
	}, nil
}

func companyBlock(ctx context.Context, database *db.DB, now time.Time, profileID, vacancyID int64, company string,
	inputs int64, analysisSet map[int64]bool) ([]CompanyRole, []CompanyDecision, error) {

	vis, err := visibleIDs(ctx, database, profileID)
	if err != nil {
		return nil, nil, err
	}
	cr, err := queryCompany(ctx, database, now, profileID, vacancyID, company, vis, inputs)
	if err != nil {
		return nil, nil, err
	}
	open := make([]CompanyRole, 0, len(cr.open))
	for _, rr := range cr.open {
		r := toRow(rr, now, inputs, analysisSet)
		open = append(open, CompanyRole{ID: r.ID, Title: r.Title, Fit: r.Fit.Score, Stage: r.Stage, Location: r.Location})
	}
	history := make([]CompanyDecision, 0, len(cr.history))
	for _, h := range cr.history {
		history = append(history, CompanyDecision{ID: h.id, Title: h.title, Decision: h.stage, Reason: h.reason, Date: h.decidedAt})
	}
	return open, history, nil
}

func roleTitles(ctx context.Context, database *db.DB, now time.Time, q string) (RoleTitlesResp, error) {
	typed, found := fit.Tokens(q), map[string]RoleTitle{}
	if n := len(strings.TrimSpace(q)); n < 2 || n > 100 || len(typed) == 0 {
		return RoleTitlesResp{Titles: []RoleTitle{}}, nil
	}
	rows, err := titleCounts(ctx, database, now, typed[0])
	if err != nil {
		return RoleTitlesResp{}, err
	}
	for _, row := range rows {
		for _, alt := range fit.TitleAlternatives(row.Title) {
			alt = strings.TrimSpace(alt)
			words := " " + strings.Join(fit.Tokens(alt), " ")
			if alt == "" || slices.ContainsFunc(typed, func(t string) bool { return !strings.Contains(words, " "+t) }) {
				continue
			}
			k := strings.ToLower(alt)
			found[k] = RoleTitle{cmp.Or(found[k].Title, alt), found[k].Count + row.Count}
		}
	}
	out := slices.AppendSeq([]RoleTitle{}, maps.Values(found))
	slices.SortFunc(out, func(a, b RoleTitle) int {
		return cmp.Or(b.Count-a.Count, strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)))
	})
	return RoleTitlesResp{Titles: out[:min(len(out), 8)]}, nil
}
