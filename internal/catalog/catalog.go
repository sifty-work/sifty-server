package catalog

import (
	"bytes"
	"cmp"
	"compress/flate"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/source"
)

type Outcome int

const (
	OutcomeNew Outcome = iota + 1
	OutcomeUpdated
	OutcomeUnchanged
	OutcomeMerged
	OutcomeTombstoned
)

type Execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type Clauses struct {
	VacancyHasNoApplication string
	VacancyHasNoDecision    string
	NotExcluded             string
}

type Owners interface {
	MoveDecisions(ctx context.Context, x Execer, keep int64, from []int64) error
	MoveApplications(ctx context.Context, x Execer, keep int64, from []int64) error
	MoveSaid(ctx context.Context, x Execer, keep int64, from []int64) error
	MoveReadMarks(ctx context.Context, x Execer, keep, from int64) error
	Clauses() Clauses
}

type Catalog struct {
	db     *db.DB
	now    func() time.Time
	owners Owners
}

func New(database *db.DB, now func() time.Time, owners Owners) *Catalog {
	return &Catalog{db: database, now: now, owners: owners}
}

func Encode(html string) (body []byte, hash string, err error) {
	plain := listing.PlainText(html)
	hash = contentHash(plain)
	body, err = compressBody(html)
	if err != nil {
		return nil, "", fmt.Errorf("catalog: encode: %w", err)
	}
	return body, hash, nil
}

func Body(blob []byte) (string, error) {
	if len(blob) == 0 {
		return "", nil
	}
	r := flate.NewReader(bytes.NewReader(blob))
	defer r.Close()
	b, err := io.ReadAll(r)
	if err != nil {
		return "", fmt.Errorf("catalog: body: decompress: %w", err)
	}
	return listing.Normalize(string(b)), nil
}

type resolved struct {
	canonURL, canonApply, company, identity string
	removed                                 bool
	matchIDs                                []int64
}

func resolve(ctx context.Context, tx *sql.Tx, p listing.Posting) (resolved, error) {
	canon, err := listing.Canonical(p.URL)
	if err != nil {
		return resolved{}, fmt.Errorf("canonical url: %w", err)
	}
	ats, _ := source.ConcreteATS(p.ApplyURL)
	if ats == "" {
		ats, _ = source.ConcreteATS(p.URL)
	}
	apply := cmp.Or(ats, source.ApplyAddress(p.ApplyURL, p.URL))
	co, id := p.Company, listing.Identity(p.Company, p.Title)
	gone, err := anyTombstoned(ctx, tx, tombstoneKeys(canon, p.URL, p.ApplyURL))
	if err != nil {
		return resolved{}, fmt.Errorf("tombstone: %w", err)
	}
	if gone {
		return resolved{removed: true}, nil
	}
	ms, err := findMatches(ctx, tx, canon, ats, id, co)
	if err != nil {
		return resolved{}, fmt.Errorf("match: %w", err)
	}
	return resolved{canonURL: canon, canonApply: apply, company: co, identity: id, matchIDs: ms}, nil
}

func (c *Catalog) Upsert(ctx context.Context, p listing.Posting, src string) (int64, Outcome, error) {
	now := c.now().UTC()
	nowStr := now.Format(time.RFC3339)

	bodyHTML := listing.Normalize(p.Text)
	newBody, newHash, err := Encode(bodyHTML)
	if err != nil {
		return 0, 0, fmt.Errorf("catalog: upsert: %w", err)
	}

	tagsJSON := marshalTags(p.Tags)
	fieldsJSON := marshalFields(p.Fields)
	publishedAt := ""
	publishedBasis := ""
	if !p.Published.IsZero() && !p.Published.After(now) {
		publishedAt = formatTime(p.Published)
		publishedBasis = p.PublishedBasis
	}
	expiresAt := formatTime(p.Expires)

	textState := string(p.TextState)
	if textState == "" {
		textState = string(listing.TextNotFetched)
	}

	tx, err := c.begin(ctx, nil)
	if err != nil {
		return 0, 0, fmt.Errorf("catalog: upsert: begin tx: %w", err)
	}
	defer tx.Rollback()

	r, err := resolve(ctx, tx, p)
	if err != nil {
		return 0, 0, fmt.Errorf("catalog: upsert: %w", err)
	}
	if r.removed {
		return 0, OutcomeTombstoned, nil
	}
	matchIDs := r.matchIDs

	if len(matchIDs) == 0 {
		row := vacancyRow{
			identity:       r.identity,
			title:          p.Title,
			company:        r.company,
			url:            r.canonURL,
			applyURL:       r.canonApply,
			location:       p.Location,
			tagsJSON:       tagsJSON,
			fieldsJSON:     fieldsJSON,
			publishedAt:    publishedAt,
			publishedBasis: publishedBasis,
			expiresAt:      expiresAt,
			firstSeen:      nowStr,
			lastSeen:       nowStr,
			textState:      textState,
			contentHash:    newHash,
			version:        1,
			body:           newBody,
		}
		if p.Requested {
			row.detailRequestedAt = nowStr
		}
		id, err := save(ctx, tx, row)
		if err != nil {
			return 0, 0, fmt.Errorf("catalog: upsert: insert: %w", err)
		}
		if err := WriteFTS(ctx, tx, id, row.title, row.tagsJSON, newBody); err != nil {
			return 0, 0, fmt.Errorf("catalog: upsert: fts: %w", err)
		}
		if err := saveSource(ctx, tx, id, src, r.canonURL, nowStr); err != nil {
			return 0, 0, fmt.Errorf("catalog: upsert: insert source: %w", err)
		}
		if err := tx.Commit(); err != nil {
			return 0, 0, fmt.Errorf("catalog: upsert: commit: %w", err)
		}
		return id, OutcomeNew, nil
	}

	if len(matchIDs) > 1 {
		sort.Slice(matchIDs, func(i, j int) bool { return matchIDs[i] < matchIDs[j] })
		if err := c.performMerge(ctx, tx, matchIDs); err != nil {
			return 0, 0, fmt.Errorf("catalog: upsert: merge: %w", err)
		}
	}
	vacancyID := matchIDs[0]

	ex, err := loadVacancy(ctx, tx, vacancyID)
	if err != nil {
		return 0, 0, fmt.Errorf("catalog: upsert: load: %w", err)
	}

	upd := ex
	if p.Requested {
		upd.detailRequestedAt = nowStr
	}

	upd.title = p.Title
	if r.company != "" && (!p.CompanyGuessed || ex.company == "") {
		upd.company = r.company
		upd.identity = listing.Identity(r.company, p.Title)
	} else {
		upd.identity = listing.Identity(ex.company, p.Title)
	}
	if p.Location != "" {
		upd.location = p.Location
	}
	if len(p.Tags) > 0 {
		upd.tagsJSON = tagsJSON
	}
	upd.fieldsJSON = mergeFields(ex.fieldsJSON, fieldsJSON)
	_, stored := source.ConcreteATS(ex.applyURL)
	if _, fresh := source.ConcreteATS(r.canonApply); ex.applyURL == "" && r.canonApply != "" || fresh && !stored {
		upd.applyURL = r.canonApply
	}
	if ex.publishedAt == "" && publishedAt != "" {
		upd.publishedAt = publishedAt
		upd.publishedBasis = publishedBasis
	}
	if expiresAt != "" {
		upd.expiresAt = expiresAt
	}

	textChanged := false
	if shouldReplaceText(listing.TextState(ex.textState), p.Text, p.TextState, ex.contentHash, newHash) {
		upd.contentHash = newHash
		upd.body = newBody
		upd.textState = textState
		upd.version = ex.version + 1
		textChanged = true
	}
	exHasText := listing.TextState(ex.textState) == listing.TextFull ||
		listing.TextState(ex.textState) == listing.TextSummary
	if !textChanged && p.TextState == listing.TextBlocked && !exHasText {
		upd.textState = textState
	}
	upd.lastSeen = nowStr

	titleChanged := p.Title != ex.title
	tagsChanged := len(p.Tags) > 0 && tagsJSON != ex.tagsJSON

	if _, err := save(ctx, tx, upd); err != nil {
		return 0, 0, fmt.Errorf("catalog: upsert: update: %w", err)
	}

	if titleChanged || tagsChanged || textChanged {
		if err := WriteFTS(ctx, tx, vacancyID, upd.title, upd.tagsJSON, upd.body); err != nil {
			return 0, 0, fmt.Errorf("catalog: upsert: fts: %w", err)
		}
	}
	if err := saveSource(ctx, tx, vacancyID, src, r.canonURL, nowStr); err != nil {
		return 0, 0, fmt.Errorf("catalog: upsert: source: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return 0, 0, fmt.Errorf("catalog: upsert: commit: %w", err)
	}

	if len(matchIDs) > 1 {
		return vacancyID, OutcomeMerged, nil
	}
	if textChanged {
		return vacancyID, OutcomeUpdated, nil
	}
	return vacancyID, OutcomeUnchanged, nil
}

type vacancyRow struct {
	id                int64
	identity          string
	title             string
	company           string
	url               string
	applyURL          string
	location          string
	tagsJSON          string
	fieldsJSON        string
	publishedAt       string
	publishedBasis    string
	expiresAt         string
	firstSeen         string
	lastSeen          string
	textState         string
	contentHash       string
	version           int
	body              []byte
	detailRequestedAt string
}

func findMatches(ctx context.Context, tx *sql.Tx, canonURL, atsApply, identity, company string) ([]int64, error) {
	var ids []int64

	aid, found, err := vacancyIDBySourceURL(ctx, tx, canonURL)
	if err != nil {
		return nil, fmt.Errorf("match by url: %w", err)
	}
	if found {
		ids = appendUnique(ids, aid)
	}

	newHost := urlHost(canonURL)
	rows, err := matchRows(ctx, tx, atsApply, identity)
	if err != nil {
		return nil, fmt.Errorf("match by apply/identity: %w", err)
	}
	for _, r := range rows {
		if atsApply != "" && r.apply == atsApply {
			ids = appendUnique(ids, r.id)
			continue
		}
		if company == "" {
			continue
		}
		if urlHost(r.url) == newHost {
			continue
		}
		if _, rATS := source.ConcreteATS(r.apply); atsApply != "" && rATS && atsApply != r.apply && urlHost(atsApply) == urlHost(r.apply) {
			continue
		}
		ids = appendUnique(ids, r.id)
	}

	return ids, nil
}

func shouldReplaceText(storedState listing.TextState, newText string, newState listing.TextState, oldHash, newHash string) bool {
	if newText == "" {
		return false
	}
	if newState == listing.TextBlocked {
		return false
	}
	if storedState == listing.TextRemoved || storedState == listing.TextNotFetched {
		return true
	}
	if storedState == listing.TextFull && newState == listing.TextSummary {
		return false
	}
	return oldHash != newHash
}

func compressBody(html string) ([]byte, error) {
	if html == "" {
		return []byte{}, nil
	}
	var buf bytes.Buffer
	w, err := flate.NewWriter(&buf, flate.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write([]byte(html)); err != nil {
		w.Close()
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func contentHash(plainText string) string {
	plainText = strings.Join(strings.Fields(plainText), " ")
	if plainText == "" {
		return ""
	}
	h := sha256.Sum256([]byte(plainText))
	return hex.EncodeToString(h[:])
}

func marshalTags(tags []string) string {
	if len(tags) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

func marshalFields(fields map[string]string) string {
	if len(fields) == 0 {
		return "{}"
	}
	b, _ := json.Marshal(fields)
	return string(b)
}

func mergeFields(existing, incoming string) string {
	var base, over map[string]string
	json.Unmarshal([]byte(existing), &base)
	json.Unmarshal([]byte(incoming), &over)
	if base == nil {
		base = make(map[string]string)
	}
	for k, v := range over {
		base[k] = v
	}
	b, _ := json.Marshal(base)
	return string(b)
}

func formatTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

func urlHost(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func appendUnique(ids []int64, id int64) []int64 {
	for _, existing := range ids {
		if existing == id {
			return ids
		}
	}
	return append(ids, id)
}

func tombstoneKeys(canonURL, rawURL, applyURL string) []string {
	keys := []string{"url:" + canonURL}
	if lk := listing.LegacyKey(rawURL); lk != "" {
		keys = append(keys, "legacy:"+lk)
	}
	if applyURL != "" {
		if lk := listing.LegacyKey(applyURL); lk != "" {
			keys = append(keys, "legacy:"+lk)
		}
		if ca, ok := source.ConcreteATS(applyURL); ok {
			keys = append(keys, "url:"+ca)
		}
	}
	return keys
}

type Known struct {
	ID         int64
	Removed    bool
	New        bool
	HasText    bool
	HasCompany bool
	Requested  time.Time
}

func (c *Catalog) Known(ctx context.Context, p listing.Posting) (Known, error) {
	tx, err := c.begin(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return Known{}, fmt.Errorf("catalog: known: begin tx: %w", err)
	}
	defer tx.Rollback()

	r, err := resolve(ctx, tx, p)
	if err != nil {
		return Known{}, fmt.Errorf("catalog: known: %w", err)
	}
	if r.removed {
		return Known{Removed: true}, nil
	}
	if len(r.matchIDs) == 0 {
		return Known{New: true}, nil
	}
	sort.Slice(r.matchIDs, func(i, j int) bool { return r.matchIDs[i] < r.matchIDs[j] })
	textState, requestedAt, company, hash, err := knownRow(ctx, tx, r.matchIDs[0])
	if err != nil {
		return Known{}, fmt.Errorf("catalog: known: load: %w", err)
	}
	hasText := hash != "" && (textState == string(listing.TextFull) || textState == string(listing.TextSummary))
	var requested time.Time
	if requestedAt != "" {
		requested, _ = time.Parse(time.RFC3339, requestedAt)
	}
	return Known{ID: r.matchIDs[0], HasText: hasText, HasCompany: company != "", Requested: requested}, nil
}

func (c *Catalog) performMerge(ctx context.Context, tx *sql.Tx, matchIDs []int64) error {
	rows := make([]vacancyRow, len(matchIDs))
	for i, id := range matchIDs {
		r, err := loadVacancy(ctx, tx, id)
		if err != nil {
			return fmt.Errorf("load vacancy %d: %w", id, err)
		}
		rows[i] = r
	}

	upd := rows[0]
	textChanged := false

	textRank := func(s string) int {
		switch listing.TextState(s) {
		case listing.TextFull:
			return 2
		case listing.TextSummary:
			return 1
		}
		return 0
	}

	for _, r := range rows[1:] {
		upd.firstSeen = pickEarlier(upd.firstSeen, r.firstSeen)
		if r.publishedAt != "" && (upd.publishedAt == "" || r.publishedAt < upd.publishedAt) {
			upd.publishedAt = r.publishedAt
			upd.publishedBasis = r.publishedBasis
		}
		if upd.applyURL == "" && r.applyURL != "" {
			upd.applyURL = r.applyURL
		}
		if textRank(r.textState) > textRank(upd.textState) {
			upd.textState = r.textState
			upd.contentHash = r.contentHash
			upd.body = r.body
			upd.version++
			textChanged = true
		}
	}

	if err := c.owners.MoveDecisions(ctx, tx, upd.id, matchIDs); err != nil {
		return fmt.Errorf("merge decisions: %w", err)
	}
	if err := c.owners.MoveApplications(ctx, tx, upd.id, matchIDs); err != nil {
		return fmt.Errorf("move applications: %w", err)
	}
	if err := c.owners.MoveSaid(ctx, tx, upd.id, matchIDs); err != nil {
		return fmt.Errorf("move said: %w", err)
	}

	if _, err := save(ctx, tx, upd); err != nil {
		return fmt.Errorf("update kept %d: %w", upd.id, err)
	}

	for _, r := range rows[1:] {
		oldID := r.id
		if err := moveSources(ctx, tx, upd.id, oldID); err != nil {
			return fmt.Errorf("move sources from %d: %w", oldID, err)
		}
		if err := repointAliases(ctx, tx, upd.id, oldID); err != nil {
			return fmt.Errorf("repoint aliases from %d: %w", oldID, err)
		}
		if err := insertAlias(ctx, tx, oldID, upd.id); err != nil {
			return fmt.Errorf("insert alias for %d: %w", oldID, err)
		}
		if err := c.owners.MoveReadMarks(ctx, tx, upd.id, oldID); err != nil {
			return fmt.Errorf("move read marks from %d: %w", oldID, err)
		}
		if err := dropVacancy(ctx, tx, oldID); err != nil {
			return fmt.Errorf("drop merged %d: %w", oldID, err)
		}
	}
	if textChanged {
		if err := WriteFTS(ctx, tx, upd.id, upd.title, upd.tagsJSON, upd.body); err != nil {
			return fmt.Errorf("fts kept %d: %w", upd.id, err)
		}
	}
	return nil
}

type VacancyText struct {
	ID, Version                                    int64
	URL, ApplyURL                                  string
	Title, Company, Location, TagsJSON, FieldsJSON string
	TextState, FirstSeen                           string
	Body                                           []byte
}

func VacancyTextByID(ctx context.Context, database *db.DB, id int64) (VacancyText, error) {
	batch, err := VacancyTexts(ctx, database, id-1, 1)
	if err != nil {
		return VacancyText{}, err
	}
	if len(batch) == 0 || batch[0].ID != id {
		return VacancyText{}, apperr.NotFound{Message: "Role not found."}
	}
	return batch[0], nil
}

func IsFKError(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

func pickEarlier(a, b string) string {
	if b == "" {
		return a
	}
	if a == "" || b < a {
		return b
	}
	return a
}
