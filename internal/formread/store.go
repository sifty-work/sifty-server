package formread

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	fold "github.com/sifty-works/sifty-server/internal/text"
)

const (
	StateRead        = "read"
	StateEmpty       = "empty"
	StateUnreadable  = "unreadable"
	StateClosed      = "closed"
	StateUnsupported = "unsupported"
)

const (
	Kind          = "prepare"
	AnswerKind    = "answer_stored"
	SourceUser    = "user"
	SourceDrafted = "drafted"
)

type Stored struct {
	Form
	ID     int64
	State  string
	Reason string
}

func (s Stored) FromSite() bool {
	return s.State == StateRead && s.System != SystemPage && s.System != SystemEmail
}

func Unchecked(ctx context.Context, database *db.DB, account, vacancy int64, reason string) error {
	_, err := database.ExecContext(ctx, `UPDATE application_form SET reason=? WHERE account=? AND vacancy=?`, reason, account, vacancy)
	return err
}

func Stale(ctx context.Context, database *db.DB, account, vacancy int64, now time.Time) (bool, error) {
	day, stale := now.Add(-24*time.Hour).UTC().Format(time.RFC3339), false
	err := database.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM application_form WHERE account=?1 AND vacancy=?2 AND state=? AND system NOT IN (?, ?)
		AND NOT EXISTS (SELECT 1 FROM application a JOIN profile p ON p.id=a.profile WHERE a.vacancy=?2 AND p.account=?1 AND a.on_fill=0)
		AND COALESCE((SELECT state='done' AND updated<? FROM job WHERE kind=? AND subject=? ORDER BY id DESC LIMIT 1), 1))`,
		account, vacancy, StateRead, SystemPage, SystemEmail, day, Kind, JobSubject(account, vacancy)).Scan(&stale)
	return stale, err
}

func Grew(before, after []Field) bool {
	sig := func(f Field) string {
		return fmt.Sprintf("%q %q %q %v %q", f.ID, f.Label, f.Kind, f.Required, f.Options)
	}
	seen := map[string]bool{}
	for _, f := range before {
		seen[sig(f)] = true
	}
	return slices.ContainsFunc(after, func(f Field) bool { return !f.Removed && !seen[sig(f)] })
}

type rowQuerier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func JobSubject(account, vacancy int64) string { return fmt.Sprintf("%d:%d", account, vacancy) }

func ParseJobSubject(subject string) (account, vacancy int64, err error) {
	if _, err = fmt.Sscanf(subject, "%d:%d", &account, &vacancy); err != nil || account <= 0 {
		return 0, 0, fmt.Errorf("formread: job subject %q has no account and vacancy", subject)
	}
	return account, vacancy, nil
}

func formID(ctx context.Context, q rowQuerier, account, vacancy int64) (int64, error) {
	var id int64
	err := q.QueryRowContext(ctx, `SELECT id FROM application_form WHERE account=? AND vacancy=?`, account, vacancy).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, apperr.NotFound{Message: "This role has no application form yet."}
	}
	return id, err
}

func Addresses(ctx context.Context, database *db.DB, vacancy int64) ([]string, error) {
	var employer, applyURL, pageURL string
	err := database.QueryRowContext(ctx,
		`SELECT COALESCE(e.url, ''), v.apply_url, v.url FROM vacancy v LEFT JOIN employer_page e ON e.vacancy=v.id WHERE v.id=?`,
		vacancy).Scan(&employer, &applyURL, &pageURL)
	if err == sql.ErrNoRows {
		return nil, apperr.NotFound{Message: "Role not found."}
	}
	if err != nil {
		return nil, fmt.Errorf("formread: addresses: %w", err)
	}
	var out []string
	for _, a := range []string{employer, applyURL, pageURL} {
		if a != "" {
			out = append(out, a)
		}
	}
	return out, nil
}

func Shortlisting(ctx context.Context, database *db.DB, vacancy int64) ([]int64, error) {
	ids, err := database.IDs(ctx,
		`SELECT DISTINCT p.account FROM decision d JOIN profile p ON p.id=d.profile WHERE d.vacancy=? AND d.stage='shortlist' AND p.account IS NOT NULL ORDER BY p.account`, vacancy)
	if err != nil {
		return nil, fmt.Errorf("formread: shortlisting accounts: %w", err)
	}
	return ids, nil
}

func Load(ctx context.Context, database *db.DB, account, vacancy int64) (Stored, bool, error) {
	var s Stored
	err := database.QueryRowContext(ctx,
		`SELECT id, url, system, state, reason, employer_text FROM application_form WHERE account=? AND vacancy=?`, account, vacancy).
		Scan(&s.ID, &s.URL, &s.System, &s.State, &s.Reason, &s.Text)
	if err == sql.ErrNoRows {
		return Stored{}, false, nil
	}
	if err != nil {
		return Stored{}, false, fmt.Errorf("formread: load: %w", err)
	}
	rows, err := database.QueryContext(ctx,
		`SELECT key, label, kind, required, options, answer, source, note, asks, sources, ready, revision, removed, changed FROM application_field WHERE form=? ORDER BY position`, s.ID)
	if err != nil {
		return Stored{}, false, fmt.Errorf("formread: load fields: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var f Field
		var options, values, asks, sources string
		if err := rows.Scan(&f.ID, &f.Label, &f.Kind, &f.Required, &options, &values, &f.Source, &f.Note, &asks, &sources, &f.Ready, &f.Revision, &f.Removed, &f.Changed); err != nil {
			return Stored{}, false, fmt.Errorf("formread: load fields: %w", err)
		}
		if err := errors.Join(json.Unmarshal([]byte(options), &f.Options), json.Unmarshal([]byte(values), &f.Values), json.Unmarshal([]byte(asks), &f.Asks), json.Unmarshal([]byte(sources), &f.Sources)); err != nil {
			return Stored{}, false, fmt.Errorf("formread: decode field: %w", err)
		}
		s.Fields = append(s.Fields, f)
	}
	if err := rows.Err(); err != nil {
		return Stored{}, false, err
	}
	return s, true, nil
}

func EmployerText(ctx context.Context, database *db.DB, account, vacancy int64) (string, error) {
	var text string
	err := database.QueryRowContext(ctx, `SELECT employer_text FROM application_form WHERE account=? AND vacancy=?`, account, vacancy).Scan(&text)
	if err != nil && err != sql.ErrNoRows {
		return "", fmt.Errorf("formread: employer text: %w", err)
	}
	return text, nil
}

func Save(ctx context.Context, database *db.DB, account, vacancy int64, f Form, state, reason string, at time.Time) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("formread: save %d: %w", vacancy, err)
	}
	defer tx.Rollback()
	if state == StateRead && len(f.Fields) == 0 {
		state = StateEmpty
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO application_form (account, vacancy, url, system, state, reason, read_at, employer_text) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(account, vacancy) DO UPDATE SET url=excluded.url, system=excluded.system, state=excluded.state, reason=excluded.reason, read_at=excluded.read_at, employer_text=excluded.employer_text
		 WHERE application_form.system<>? OR excluded.state=?`,
		account, vacancy, f.URL, f.System, state, reason, at.UTC().Format(time.RFC3339), f.Text, SystemPage, StateRead)
	var form int64
	if err == nil {
		form, err = formID(ctx, tx, account, vacancy)
	}
	if err == nil && f.System != SystemEmail {
		_, err = tx.ExecContext(ctx, `DELETE FROM application_field WHERE form=? AND key IN (?, ?)`, form, EmailSubject, EmailLetter)
	}
	if err == nil && (state == StateRead || state == StateEmpty) {
		err = saveFields(ctx, tx, form, f.Fields)
	}
	if err != nil {
		return fmt.Errorf("formread: save %d: %w", vacancy, err)
	}
	return tx.Commit()
}

const requirementsChanged = "answer<>'[]' AND (kind<>excluded.kind OR required<>excluded.required OR options<>excluded.options)"

func saveFields(ctx context.Context, tx *sql.Tx, form int64, fields []Field) error {
	old := map[string]string{}
	rows, err := tx.QueryContext(ctx, `SELECT key, label FROM application_field WHERE form=?`, form)
	if err != nil {
		return err
	}
	for rows.Next() {
		var key, label string
		if err := rows.Scan(&key, &label); err != nil {
			rows.Close()
			return err
		}
		old[key] = label
	}
	rows.Close()
	keys := matchKeys(old, fields)
	for _, key := range keys {
		delete(old, key)
	}
	for key := range old {
		if _, err := tx.ExecContext(ctx, `DELETE FROM application_field WHERE form=? AND key=? AND source<>? AND NOT ready`, form, key, SourceUser); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE application_field SET removed=1 WHERE form=? AND key=?`, form, key); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM answer_version WHERE form=? AND key NOT IN (SELECT key FROM application_field WHERE form=?)`, form, form); err != nil {
		return err
	}
	for i, field := range fields {
		options, _ := json.Marshal(append([]string{}, field.Options...))
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO application_field (form, key, position, label, kind, required, options) VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(form, key) DO UPDATE SET position=excluded.position, label=excluded.label, kind=excluded.kind, required=excluded.required, options=excluded.options, removed=0,
			 changed=changed OR (`+requirementsChanged+`), ready=ready AND NOT (`+requirementsChanged+`)`,
			form, keys[i], i, field.Label, field.Kind, field.Required, string(options)); err != nil {
			return err
		}
	}
	return nil
}

func matchKeys(old map[string]string, fields []Field) []string {
	byLabel, oldCount, newCount, exact := map[string]string{}, map[string]int{}, map[string]int{}, map[string]bool{}
	for key, label := range old {
		label = fold.Fold(label)
		byLabel[label] = key
		oldCount[label]++
	}
	for _, f := range fields {
		newCount[fold.Fold(f.Label)]++
		_, exact[f.ID] = old[f.ID]
	}
	keys := make([]string, len(fields))
	for i, f := range fields {
		keys[i] = f.ID
		label := fold.Fold(f.Label)
		if k := byLabel[label]; !exact[f.ID] && !exact[k] && oldCount[label] == 1 && newCount[label] == 1 {
			keys[i] = k
		}
	}
	return keys
}
