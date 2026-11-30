package formread

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/url"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
)

const (
	SystemPage   = "page"
	SystemEmail  = "email"
	EmailSubject = "email_subject"
	EmailLetter  = "email_letter"
)

var ErrChangedElsewhere = apperr.Conflict{Message: "This answer was changed elsewhere"}

type Subject struct {
	ID      int64
	Title   string
	Company string
}

func SubjectOf(ctx context.Context, database *db.DB, vacancy int64) (Subject, error) {
	s := Subject{ID: vacancy}
	return s, database.QueryRowContext(ctx, `SELECT title, company FROM vacancy WHERE id=?`, vacancy).Scan(&s.Title, &s.Company)
}

func FindVacancy(ctx context.Context, database *db.DB, canonical func(string) (string, error), page string) (Subject, error) {
	u, _ := url.Parse(page)
	rows, err := database.QueryContext(ctx,
		`SELECT v.id, v.title, v.company, a.value FROM vacancy v LEFT JOIN employer_page e ON e.vacancy=v.id,
		 json_each(json_array(v.url, v.apply_url, e.url)) a WHERE instr(a.value, ?)>0 ORDER BY v.id DESC`, u.Hostname())
	if err != nil {
		return Subject{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var s Subject
		var address string
		if err := rows.Scan(&s.ID, &s.Title, &s.Company, &address); err != nil {
			return Subject{}, err
		}
		if c, err := canonical(address); err == nil && c == page {
			return s, nil
		}
	}
	return Subject{}, rows.Err()
}

func Pasteable(ctx context.Context, database *db.DB, account, vacancy int64) error {
	stored, have, err := Load(ctx, database, account, vacancy)
	if err != nil || !have || stored.State != StateRead || stored.System == SystemPage || stored.System == SystemEmail {
		return err
	}
	return apperr.Invalid{Message: "This form was read from " + stored.System + "; Paste is only for a form that could not be read."}
}

func Merge(ctx context.Context, database *db.DB, account, vacancy int64, page string, fields []Field, at time.Time) ([]Field, error) {
	stored, _, err := Load(ctx, database, account, vacancy)
	if err != nil {
		return nil, err
	}
	form, old, byKey := stored.Form, map[string]string{}, map[string]Field{}
	if stored.State != StateRead || stored.System == SystemEmail {
		form = Form{URL: page, System: SystemPage}
	}
	for _, f := range form.Fields {
		old[f.ID], byKey[f.ID] = f.Label, f
	}
	keys, out := matchKeys(old, fields), make([]Field, len(fields))
	for i, key := range keys {
		if out[i] = byKey[key]; out[i].ID == "" {
			out[i] = fields[i]
			form.Fields = append(form.Fields, fields[i])
		}
	}
	return out, Save(ctx, database, account, vacancy, form, StateRead, "", at)
}

func encode(list []string) string {
	b, _ := json.Marshal(append([]string{}, list...))
	return string(b)
}

func SaveAnswers(ctx context.Context, database *db.DB, account, vacancy int64, fields []Field) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	form, err := formID(ctx, tx, account, vacancy)
	if err != nil {
		return err
	}
	for _, f := range fields {
		values, asks, sources := encode(f.Values), encode(f.Asks), encode(f.Sources)
		res, err := tx.ExecContext(ctx,
			`UPDATE application_field SET answer=?, source=?, note=?, asks=?, sources=?, ready=0, changed=0, revision=revision+1
			 WHERE form=? AND key=? AND source<>? AND (answer<>? OR source<>? OR note<>? OR asks<>? OR sources<>?)`,
			values, f.Source, f.Note, asks, sources, form, f.ID, SourceUser, values, f.Source, f.Note, asks, sources)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			if err := appendVersion(ctx, tx, form, f.ID, values, f.Source, f.Basis); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

func Edit(ctx context.Context, database *db.DB, account, vacancy int64, key string, values []string, revision int64, source string, basis Basis) error {
	if source != SourceUser && source != SourceDrafted {
		return apperr.Invalid{Message: "The source of an answer is user or drafted."}
	}
	encoded, asks, sources := encode(values), encode(basis.Asks), encode(basis.Sources)
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	form, err := formID(ctx, tx, account, vacancy)
	if err != nil {
		return err
	}
	if err := edit(ctx, tx, form, key, encoded, source, asks, sources, revision); err != nil {
		return err
	}
	if err := appendVersion(ctx, tx, form, key, encoded, source, basis); err != nil {
		return err
	}
	return tx.Commit()
}

func edit(ctx context.Context, tx *sql.Tx, form int64, key, encoded, source, asks, sources string, revision int64) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE application_field SET answer=?, source=?, note='', asks=?, sources=?, ready=0, changed=0, revision=revision+1
		 WHERE form=? AND key=? AND revision=?`,
		encoded, source, asks, sources, form, key, revision)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrChangedElsewhere
	}
	return nil
}

func SetReady(ctx context.Context, database *db.DB, account, vacancy int64, key string, ready bool, revision int64) error {
	form, err := formID(ctx, database, account, vacancy)
	if err != nil {
		return err
	}
	res, err := database.ExecContext(ctx,
		`UPDATE application_field SET ready=(? AND answer<>'[]'), changed=changed AND NOT ? WHERE form=? AND key=? AND revision=?`,
		ready, ready, form, key, revision)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrChangedElsewhere
	}
	return nil
}
