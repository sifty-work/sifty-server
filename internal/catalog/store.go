package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
)

type QueryRower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (c *Catalog) begin(ctx context.Context, opts *sql.TxOptions) (*sql.Tx, error) {
	return c.db.BeginTx(ctx, opts)
}

func CountUnexcluded(ctx context.Context, x QueryRower, notExcluded string, account int64) (int, error) {
	var n int
	if err := x.QueryRowContext(ctx, `SELECT count(*) FROM vacancy WHERE `+notExcluded, account).Scan(&n); err != nil {
		return 0, fmt.Errorf("catalog: count unexcluded: %w", err)
	}
	return n, nil
}

func (c *Catalog) excludedCount(ctx context.Context, notExcluded, title, company, identity, applyURL string) (int, error) {
	var n int
	err := c.db.QueryRowContext(ctx,
		`SELECT count(*) FROM (SELECT ? AS title, ? AS company, ? AS identity, ? AS apply_url) WHERE NOT `+notExcluded,
		title, company, identity, applyURL,
	).Scan(&n)
	return n, err
}

func WriteFTS(ctx context.Context, tx *sql.Tx, id int64, title, tagsJSON string, body []byte) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM vacancy_fts WHERE rowid = ?`, id); err != nil {
		return fmt.Errorf("catalog: fts delete %d: %w", id, err)
	}
	var plainText string
	if len(body) > 0 {
		h, err := Body(body)
		if err != nil {
			return fmt.Errorf("catalog: fts body %d: %w", id, err)
		}
		plainText = listing.PlainText(h)
	}
	var tags []string
	json.Unmarshal([]byte(tagsJSON), &tags)
	tagsText := strings.Join(tags, " ")
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO vacancy_fts(rowid, title, tags, text) VALUES(?, ?, ?, ?)`,
		id, listing.FTSNorm(title), listing.FTSNorm(tagsText), listing.FTSNorm(plainText)); err != nil {
		return fmt.Errorf("catalog: fts insert %d: %w", id, err)
	}
	return nil
}

func save(ctx context.Context, tx *sql.Tx, v vacancyRow) (int64, error) {
	if v.body == nil {
		v.body = []byte{}
	}
	if v.id == 0 {
		res, err := tx.ExecContext(ctx, `
			INSERT INTO vacancy
				(identity, title, company, url, apply_url, location, tags, source_fields,
				 published_at, published_basis, expires_at,
				 first_seen, last_seen, text_state, content_hash, version, body,
				 detail_requested_at)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
			v.identity, v.title, v.company, v.url, v.applyURL, v.location,
			v.tagsJSON, v.fieldsJSON,
			v.publishedAt, v.publishedBasis, v.expiresAt,
			v.firstSeen, v.lastSeen, v.textState, v.contentHash, v.version, v.body,
			v.detailRequestedAt)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	_, err := tx.ExecContext(ctx, `
		UPDATE vacancy SET
			identity=?, title=?, company=?, location=?, tags=?, source_fields=?,
			apply_url=?, published_at=?, published_basis=?, expires_at=?,
			last_seen=?, text_state=?, content_hash=?, version=?, body=?,
			detail_requested_at=?
		WHERE id=?`,
		v.identity, v.title, v.company, v.location, v.tagsJSON, v.fieldsJSON,
		v.applyURL, v.publishedAt, v.publishedBasis, v.expiresAt,
		v.lastSeen, v.textState, v.contentHash, v.version, v.body,
		v.detailRequestedAt, v.id)
	return v.id, err
}

func loadVacancy(ctx context.Context, tx *sql.Tx, id int64) (vacancyRow, error) {
	var ex vacancyRow
	err := tx.QueryRowContext(ctx, `
		SELECT id, identity, title, company, url, apply_url, location, tags, source_fields,
		       published_at, published_basis, expires_at,
		       first_seen, last_seen, text_state, content_hash, version, body,
		       detail_requested_at
		FROM vacancy WHERE id = ?`, id).Scan(
		&ex.id, &ex.identity, &ex.title, &ex.company, &ex.url, &ex.applyURL, &ex.location,
		&ex.tagsJSON, &ex.fieldsJSON,
		&ex.publishedAt, &ex.publishedBasis, &ex.expiresAt,
		&ex.firstSeen, &ex.lastSeen, &ex.textState, &ex.contentHash, &ex.version, &ex.body,
		&ex.detailRequestedAt)
	return ex, err
}

func saveSource(ctx context.Context, tx *sql.Tx, vacancyID int64, src, u, seenAt string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO vacancy_source (vacancy_id, source, url, seen_at) VALUES (?, ?, ?, ?)
		ON CONFLICT DO UPDATE SET seen_at = excluded.seen_at, missed = 0`,
		vacancyID, src, u, seenAt)
	return err
}

func (c *Catalog) LinkSource(ctx context.Context, canonURL, src string) error {
	_, err := c.db.ExecContext(ctx, `
		INSERT INTO vacancy_source (vacancy_id, source, url, seen_at)
		SELECT vacancy_id, ?, url, ? FROM vacancy_source WHERE url = ? LIMIT 1
		ON CONFLICT DO UPDATE SET seen_at = excluded.seen_at, missed = 0`,
		src, c.now().UTC().Format(time.RFC3339), canonURL)
	if err != nil {
		return fmt.Errorf("catalog: link source: %w", err)
	}
	return nil
}

func vacancyIDBySourceURL(ctx context.Context, tx *sql.Tx, canonURL string) (int64, bool, error) {
	var id int64
	err := tx.QueryRowContext(ctx, `SELECT vacancy_id FROM vacancy_source WHERE url = ?`, canonURL).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	return id, true, nil
}

type matchRow struct {
	id         int64
	url, apply string
}

func matchRows(ctx context.Context, tx *sql.Tx, atsApply, identity string) ([]matchRow, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT id, url, apply_url FROM vacancy
		WHERE (? != '' AND apply_url = ?) OR (identity = ? AND company != '')`,
		atsApply, atsApply, identity)
	if err != nil {
		return nil, err
	}
	var out []matchRow
	for rows.Next() {
		var r matchRow
		if err := rows.Scan(&r.id, &r.url, &r.apply); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, r)
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return out, nil
}

func anyTombstoned(ctx context.Context, tx *sql.Tx, keys []string) (bool, error) {
	if len(keys) == 0 {
		return false, nil
	}
	ph := strings.Repeat("?,", len(keys))
	args := make([]any, len(keys))
	for i, k := range keys {
		args[i] = k
	}
	var n int
	err := tx.QueryRowContext(ctx,
		`SELECT count(*) FROM tombstone WHERE key IN (`+ph[:len(ph)-1]+`)`,
		args...).Scan(&n)
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

func dropVacancy(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM vacancy_alias WHERE new_id=?`, id); err != nil {
		return fmt.Errorf("catalog: drop: aliases %d: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM vacancy_fts WHERE rowid=?`, id); err != nil {
		return fmt.Errorf("catalog: drop: fts %d: %w", id, err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM vacancy WHERE id=?`, id); err != nil {
		return fmt.Errorf("catalog: drop: vacancy %d: %w", id, err)
	}
	return nil
}

func vacancyAddresses(ctx context.Context, tx *sql.Tx, id int64) (vacURL, applyURL string, found bool, err error) {
	err = tx.QueryRowContext(ctx,
		`SELECT url, apply_url FROM vacancy WHERE id=?`, id).Scan(&vacURL, &applyURL)
	if err == sql.ErrNoRows {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return vacURL, applyURL, true, nil
}

func addTombstone(ctx context.Context, tx *sql.Tx, key string) error {
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO tombstone (key) VALUES (?)`, key)
	return err
}

func addSourceTombstones(ctx context.Context, tx *sql.Tx, id int64) error {
	_, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO tombstone (key) SELECT 'url:'||url FROM vacancy_source WHERE vacancy_id=?`, id)
	return err
}

func knownRow(ctx context.Context, tx *sql.Tx, id int64) (textState, requestedAt, company, hash string, err error) {
	err = tx.QueryRowContext(ctx,
		`SELECT text_state, detail_requested_at, company, content_hash FROM vacancy WHERE id = ?`, id).
		Scan(&textState, &requestedAt, &company, &hash)
	return
}

func moveSources(ctx context.Context, tx *sql.Tx, keep, from int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE vacancy_source SET vacancy_id = ? WHERE vacancy_id = ?`,
		keep, from)
	return err
}

func repointAliases(ctx context.Context, tx *sql.Tx, keep, from int64) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE vacancy_alias SET new_id = ? WHERE new_id = ?`,
		keep, from)
	return err
}

func insertAlias(ctx context.Context, tx *sql.Tx, from, keep int64) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO vacancy_alias (old_id, new_id) VALUES (?, ?)`,
		from, keep)
	return err
}

func (c *Catalog) OptimizeIndex(ctx context.Context) error {
	if _, err := c.db.ExecContext(ctx, `INSERT INTO vacancy_fts(vacancy_fts) VALUES('optimize')`); err != nil {
		return fmt.Errorf("catalog: optimize index: %w", err)
	}
	return nil
}

func TitleCompany(ctx context.Context, database *db.DB, id int64) (string, string, error) {
	var title, company string
	err := database.QueryRowContext(ctx, `SELECT title, company FROM vacancy WHERE id = ?`, id).Scan(&title, &company)
	if err == sql.ErrNoRows {
		return "", "", nil
	}
	if err != nil {
		return "", "", fmt.Errorf("catalog: title and company: %w", err)
	}
	return title, company, nil
}

func (c *Catalog) OwnSourcesOnly(ctx context.Context, id int64) error {
	if _, err := c.db.ExecContext(ctx, `UPDATE vacancy SET own_sources_only=1 WHERE id=?`, id); err != nil {
		return fmt.Errorf("catalog: own sources only: %w", err)
	}
	return nil
}

func (c *Catalog) MarkRequested(ctx context.Context, id int64, at time.Time) error {
	_, err := c.db.ExecContext(ctx,
		`UPDATE vacancy SET detail_requested_at=? WHERE id=?`, at.UTC().Format(time.RFC3339), id)
	if err != nil {
		return fmt.Errorf("catalog: mark requested: %w", err)
	}
	return nil
}

func VacancyTexts(ctx context.Context, database *db.DB, after int64, limit int) ([]VacancyText, error) {
	rows, err := database.QueryContext(ctx,
		`SELECT v.id, v.version, v.url, v.apply_url, v.title, v.company, v.location, v.tags, v.source_fields, v.text_state, v.first_seen, v.body
		 FROM vacancy v
		 WHERE v.id>? ORDER BY v.id LIMIT ?`, after, limit)
	if err != nil {
		return nil, fmt.Errorf("catalog: vacancy texts: %w", err)
	}
	defer rows.Close()
	var out []VacancyText
	for rows.Next() {
		var r VacancyText
		if err := rows.Scan(&r.ID, &r.Version, &r.URL, &r.ApplyURL, &r.Title, &r.Company, &r.Location, &r.TagsJSON, &r.FieldsJSON,
			&r.TextState, &r.FirstSeen, &r.Body); err != nil {
			return nil, fmt.Errorf("catalog: vacancy texts: scan: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (c *Catalog) MarkMissed(ctx context.Context, sources []string, listed map[string]bool) error {
	srcs, _ := json.Marshal(sources)
	seen, _ := json.Marshal(slices.Collect(maps.Keys(listed)))
	if _, err := c.db.ExecContext(ctx, `UPDATE vacancy_source SET missed = missed + 1 WHERE missed < 2
		AND source IN (SELECT value FROM json_each(?)) AND url NOT IN (SELECT value FROM json_each(?))`, string(srcs), string(seen)); err != nil {
		return fmt.Errorf("catalog: mark missed: %w", err)
	}
	return nil
}

func Delete(ctx context.Context, database *db.DB, id int64) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("catalog: delete: begin tx: %w", err)
	}
	defer tx.Rollback()

	vacURL, applyURL, found, err := vacancyAddresses(ctx, tx, id)
	if err != nil {
		return fmt.Errorf("catalog: delete: load: %w", err)
	}
	if !found {
		return nil
	}

	for _, k := range tombstoneKeys(vacURL, vacURL, applyURL) {
		if err := addTombstone(ctx, tx, k); err != nil {
			return fmt.Errorf("catalog: delete: tombstone: %w", err)
		}
	}
	if err := addSourceTombstones(ctx, tx, id); err != nil {
		return fmt.Errorf("catalog: delete: tombstone sources: %w", err)
	}

	if err := dropVacancy(ctx, tx, id); err != nil {
		return err
	}
	return tx.Commit()
}
