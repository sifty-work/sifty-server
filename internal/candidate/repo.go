package candidate

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/text"
)

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

type profileRow struct {
	id   int64
	data string
}

type evidenceRow struct {
	id    int64
	state string
	chars int
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func queryAll[T any](ctx context.Context, q querier, what, query string, scan func(rowScanner) (T, error), args ...any) ([]T, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("candidate: %s: %w", what, err)
	}
	defer rows.Close()
	var out []T
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return nil, fmt.Errorf("candidate: scan %s: %w", what, err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("candidate: %s: %w", what, err)
	}
	return out, nil
}

func beginTx(ctx context.Context, database *db.DB) (*sql.Tx, error) {
	return database.BeginTx(ctx, nil)
}

func run(ctx context.Context, x execer, what, query string, args ...any) (sql.Result, error) {
	res, err := x.ExecContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("candidate: %s: %w", what, err)
	}
	return res, nil
}

func insertRow(ctx context.Context, x execer, what, query string, args ...any) (int64, error) {
	res, err := run(ctx, x, what, query, args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func affected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func lookup(err error, what string, missing error) error {
	if err == sql.ErrNoRows {
		return missing
	}
	if err != nil {
		return fmt.Errorf("candidate: %s: %w", what, err)
	}
	return nil
}

type rower interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func selectMe(ctx context.Context, q rower, account int64) (string, bool, error) {
	var data string
	err := q.QueryRowContext(ctx, `SELECT data FROM me WHERE account=?`, account).Scan(&data)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("candidate: load me: %w", err)
	}
	return data, true, nil
}

func upsertMe(ctx context.Context, x execer, account int64, data string) error {
	_, err := run(ctx, x, "save me", `INSERT INTO me (account, data) VALUES (?, ?) ON CONFLICT(account) DO UPDATE SET data=excluded.data`, account, data)
	return err
}

const activeProfileKey = "active_profile"

func selectActiveProfileSetting(ctx context.Context, database *db.DB, account int64) (int64, bool, error) {
	v, ok, err := auth.Setting(ctx, database, account, activeProfileKey)
	if err != nil || !ok {
		return 0, false, err
	}
	id, err := strconv.ParseInt(v, 10, 64)
	if err != nil || id <= 0 {
		return 0, false, nil
	}
	err = database.QueryRowContext(ctx, `SELECT id FROM profile WHERE id=? AND account=?`, id, account).Scan(&id)
	if err == sql.ErrNoRows {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("candidate: check active profile: %w", err)
	}
	return id, true, nil
}

func setActiveProfile(ctx context.Context, x execer, account, id int64) error {
	if err := auth.SetSetting(ctx, x, account, activeProfileKey, strconv.FormatInt(id, 10)); err != nil {
		return fmt.Errorf("candidate: set active profile: %w", err)
	}
	return nil
}

func firstProfileID(ctx context.Context, database *db.DB, account int64) (int64, error) {
	const first = `SELECT id FROM profile WHERE account=? ORDER BY id LIMIT 1`
	var id int64
	err := database.QueryRowContext(ctx, first, account).Scan(&id)
	if err != sql.ErrNoRows {
		return id, lookup(err, "first profile", apperr.NotFound{Message: "Profile not found."})
	}
	tx, err := beginTx(ctx, database)
	if err != nil {
		return 0, fmt.Errorf("candidate: default profile tx: %w", err)
	}
	defer tx.Rollback()
	res, err := run(ctx, tx, "create default profile", `INSERT INTO profile (account, data) SELECT ?, '{"name":"Default"}' WHERE NOT EXISTS (SELECT 1 FROM profile WHERE account=?)`, account, account)
	if err != nil {
		return 0, err
	}
	if err := tx.QueryRowContext(ctx, first, account).Scan(&id); err != nil {
		return 0, fmt.Errorf("candidate: default profile: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		if err := setActiveProfile(ctx, tx, account, id); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func ProfileAccount(ctx context.Context, q rower, id int64) (int64, error) {
	var account int64
	err := lookup(q.QueryRowContext(ctx, `SELECT account FROM profile WHERE id=? AND account IS NOT NULL`, id).Scan(&account), "profile account", apperr.NotFound{Message: "Profile not found."})
	return account, err
}

func selectProfileData(ctx context.Context, database *db.DB, account, id int64) (string, error) {
	var data string
	err := lookup(database.QueryRowContext(ctx, `SELECT data FROM profile WHERE id=? AND account=?`, id, account).Scan(&data), "load profile", apperr.NotFound{Message: "Profile not found."})
	return data, err
}

func selectProfiles(ctx context.Context, database *db.DB, account int64) ([]profileRow, error) {
	return queryAll(ctx, database, "list profiles", `SELECT id, data FROM profile WHERE account=? ORDER BY id`, func(r rowScanner) (profileRow, error) {
		var p profileRow
		err := r.Scan(&p.id, &p.data)
		return p, err
	}, account)
}

func insertProfile(ctx context.Context, database *db.DB, account int64, data string) (int64, error) {
	return insertRow(ctx, database, "create profile", `INSERT INTO profile (account, data) VALUES (?, ?)`, account, data)
}

func updateProfileData(ctx context.Context, x execer, account, id int64, data string) error {
	_, err := run(ctx, x, "save profile", `UPDATE profile SET data=? WHERE id=? AND account=?`, data, id, account)
	return err
}

func deleteProfileCascade(ctx context.Context, tx *sql.Tx, owners Owners, account, id int64) error {
	if err := owners.DeleteProfileExclusions(ctx, tx, account, id); err != nil {
		return fmt.Errorf("candidate: delete profile exclusions: %w", err)
	}
	_, err := run(ctx, tx, "delete profile", `DELETE FROM profile WHERE id=? AND account=?`, id, account)
	return err
}

const qaColumns = `SELECT q.id, q.question, q.answer, q.created_at, q.updated_at, q.company, COALESCE(q.vacancy, 0), q.group_name
	FROM qa q`

func scanQA(r rowScanner) (QAItem, error) {
	var it QAItem
	err := r.Scan(&it.ID, &it.Question, &it.Answer, &it.CreatedAt, &it.UpdatedAt, &it.Company, &it.Vacancy, &it.Heading)
	it.Group = text.Key(it.Question)
	return it, err
}

func selectQAs(ctx context.Context, database *db.DB, account int64) ([]QAItem, error) {
	return queryAll(ctx, database, "list qa", qaColumns+` WHERE q.account=? ORDER BY q.updated_at DESC, q.id DESC`, scanQA, account)
}

func selectVacancyQAs(ctx context.Context, database *db.DB, account, vacancy int64) ([]QAItem, error) {
	return queryAll(ctx, database, "list qa of vacancy", qaColumns+` WHERE q.account=? AND COALESCE(q.vacancy, 0)=? ORDER BY q.updated_at DESC, q.id DESC`, scanQA, account, vacancy)
}

func selectQA(ctx context.Context, database *db.DB, account, id int64) (QAItem, error) {
	it, err := scanQA(database.QueryRowContext(ctx, qaColumns+` WHERE q.id=? AND q.account=?`, id, account))
	return it, lookup(err, "load qa", apperr.NotFound{Message: "Q&A entry not found."})
}

func insertQA(ctx context.Context, database *db.DB, account int64, question, answer, company string, vacancy int64, now string) (int64, error) {
	return insertRow(ctx, database, "create qa",
		`INSERT INTO qa (account, question, answer, company, vacancy, created_at, updated_at) VALUES (?, ?, ?, ?, NULLIF(?, 0), ?, ?)`,
		account, question, answer, company, vacancy, now, now)
}

func updateQA(ctx context.Context, database *db.DB, account int64, it QAItem) error {
	_, err := run(ctx, database, "update qa",
		`UPDATE qa SET question=?, answer=?, company=?, group_name=?, updated_at=? WHERE id=? AND account=?`, it.Question, it.Answer, it.Company, it.Heading, it.UpdatedAt, it.ID, account)
	return err
}

func deleteQA(ctx context.Context, database *db.DB, account, id int64) error {
	n, err := affected(run(ctx, database, "delete qa", `DELETE FROM qa WHERE id=? AND account=?`, id, account))
	if err == nil && n == 0 {
		return apperr.NotFound{Message: "Q&A entry not found."}
	}
	return err
}

type saidRow struct {
	item    SaidItem
	vacancy int64
}

func selectSaid(ctx context.Context, database *db.DB, account, vacancy int64, states []string) ([]saidRow, error) {
	return queryAll(ctx, database, "list said",
		`SELECT s.id, s.text, s.state, s.company, COALESCE(s.vacancy, 0), s.question, s.created_at, s.statement, s.topic FROM said s
		 WHERE s.account=? AND (?=0 OR s.vacancy=?)
		   AND instr(','||?||',', ','||s.state||',')>0 ORDER BY s.id DESC`,
		func(r rowScanner) (saidRow, error) {
			var it saidRow
			err := r.Scan(&it.item.ID, &it.item.Text, &it.item.State, &it.item.Company, &it.vacancy, &it.item.Question, &it.item.CreatedAt, &it.item.Statement, &it.item.Topic)
			return it, err
		}, account, vacancy, vacancy, strings.Join(states, ","))
}

func updateSaid(ctx context.Context, database *db.DB, account, id int64, text any, state *string) error {
	n, err := affected(run(ctx, database, "update said", `UPDATE said SET text=COALESCE(?, text), state=COALESCE(?, state), statement=CASE WHEN ? IS NULL THEN statement ELSE '' END WHERE id=? AND account=?`, text, state, text, id, account))
	if err == nil && n == 0 {
		return apperr.NotFound{Message: "Entry not found."}
	}
	return err
}

func setSaidTopic(ctx context.Context, database *db.DB, account, id int64, statement, topic string) error {
	_, err := run(ctx, database, "classify said", `UPDATE said SET statement=?, topic=? WHERE id=? AND account=? AND topic=''`, statement, topic, id, account)
	return err
}

func setQAHeading(ctx context.Context, database *db.DB, account, id int64, heading string) error {
	_, err := run(ctx, database, "classify qa", `UPDATE qa SET group_name=? WHERE id=? AND account=? AND group_name=''`, heading, id, account)
	return err
}

func insertSaid(ctx context.Context, database *db.DB, account int64, text, company string, vacancy int64, question, now string) (int64, error) {
	return insertRow(ctx, database, "save said", `INSERT INTO said (account, text, original, state, company, vacancy, question, created_at) VALUES (?, ?, ?, 'proposed', ?, NULLIF(?, 0), ?, ?)`, account, text, text, company, vacancy, question, now)
}

func deleteSaid(ctx context.Context, database *db.DB, account, id int64) error {
	n, err := affected(run(ctx, database, "delete said", `DELETE FROM said WHERE id=? AND account=?`, id, account))
	if err == nil && n == 0 {
		return apperr.NotFound{Message: "Entry not found."}
	}
	return err
}

const documentCols = `id, name, kind, state, state_reason, char_count, evidence, cv, text, file_name, address, created_at`

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDocument(s rowScanner) (documentRow, error) {
	var row documentRow
	err := s.Scan(&row.ID, &row.Name, &row.Kind, &row.State, &row.StateReason, &row.CharCount, &row.Evidence, &row.CV, &row.Text, &row.FileName, &row.Address, &row.CreatedAt)
	return row, err
}

func loadDocumentRow(ctx context.Context, database *db.DB, account, id int64) (documentRow, error) {
	row, err := scanDocument(database.QueryRowContext(ctx, `SELECT `+documentCols+` FROM document WHERE id=? AND account=?`, id, account))
	if err = lookup(err, "load document", apperr.NotFound{Message: "Document not found."}); err != nil {
		return documentRow{}, err
	}
	return row, nil
}

func selectCVDocument(ctx context.Context, database *db.DB, account int64) (documentRow, error) {
	return scanDocument(database.QueryRowContext(ctx, `SELECT `+documentCols+` FROM document WHERE cv=1 AND account=?`, account))
}

func DocumentText(ctx context.Context, database *db.DB, id int64) (text string, account int64, exists bool, err error) {
	err = database.QueryRowContext(ctx, `SELECT text, COALESCE(account, 0) FROM document WHERE id=?`, id).Scan(&text, &account)
	if err == sql.ErrNoRows {
		return "", 0, false, nil
	}
	return text, account, err == nil, err
}

func DocumentName(ctx context.Context, database *db.DB, id int64) (string, error) {
	var name string
	err := database.QueryRowContext(ctx, `SELECT name FROM document WHERE id=?`, id).Scan(&name)
	if err == sql.ErrNoRows {
		return "", nil
	}
	return name, err
}

func selectDocumentByKey(ctx context.Context, database *db.DB, account int64, key string) (documentRow, bool, error) {
	row, err := scanDocument(database.QueryRowContext(ctx, `SELECT `+documentCols+` FROM document WHERE address_key=? AND account=?`, key, account))
	if err == sql.ErrNoRows {
		return documentRow{}, false, nil
	}
	if err != nil {
		return documentRow{}, false, fmt.Errorf("candidate: find document by address: %w", err)
	}
	return row, true, nil
}

func selectDocuments(ctx context.Context, database *db.DB, account int64) ([]documentRow, error) {
	return queryAll(ctx, database, "list documents", `SELECT `+documentCols+` FROM document WHERE account=? ORDER BY id DESC`, scanDocument, account)
}

func insertDocument(ctx context.Context, database *db.DB, account int64, d documentRow, key string) (int64, error) {
	return insertRow(ctx, database, "save document",
		`INSERT INTO document (account, name, kind, state, state_reason, char_count, evidence, text, file_name, address, address_key, created_at) VALUES (?, ?, ?, ?, ?, ?, 0, ?, '', ?, ?, ?)`,
		account, d.Name, d.Kind, d.State, d.StateReason, d.CharCount, d.Text, d.Address, key, d.CreatedAt)
}

func updateDocumentFileName(ctx context.Context, database *db.DB, id int64, fileName string) error {
	_, err := run(ctx, database, "update document file_name", `UPDATE document SET file_name=? WHERE id=?`, fileName, id)
	return err
}

func deleteDocumentRow(ctx context.Context, database *db.DB, id int64) error {
	_, err := run(ctx, database, "delete document", `DELETE FROM document WHERE id=?`, id)
	return err
}

func updateDocumentText(ctx context.Context, database *db.DB, id int64, text, state, stateReason string) error {
	_, err := run(ctx, database, "update document text",
		`UPDATE document SET text=?, char_count=?, state=?, state_reason=? WHERE id=?`,
		text, len([]rune(text)), state, stateReason, id)
	return err
}

func updateDocumentEvidence(ctx context.Context, database *db.DB, account, id int64, evidence bool) error {
	n, err := affected(run(ctx, database, "set evidence", `UPDATE document SET evidence=? WHERE id=? AND account=?`, evidence, id, account))
	if err == nil && n == 0 {
		return apperr.NotFound{Message: "Document not found."}
	}
	return err
}

func updateDocumentCV(ctx context.Context, database *db.DB, account, id int64, cv bool) error {
	row, err := loadDocumentRow(ctx, database, account, id)
	if err != nil {
		return err
	}
	if cv && row.Kind != "pdf" {
		return apperr.Invalid{Message: "Only a PDF can be the CV."}
	}
	if cv {
		if _, err := run(ctx, database, "clear cv", `UPDATE document SET cv=0 WHERE cv=1 AND account=?`, account); err != nil {
			return err
		}
	}
	_, err = run(ctx, database, "set cv", `UPDATE document SET cv=? WHERE id=?`, cv, id)
	return err
}

func updateDocumentState(ctx context.Context, database *db.DB, id int64, state, reason string) error {
	_, err := run(ctx, database, "set document state", `UPDATE document SET state=?, state_reason=? WHERE id=?`, state, reason, id)
	return err
}

func updateDocumentAnalysisCancelled(ctx context.Context, database *db.DB, id int64) error {
	_, err := run(ctx, database, "set cancelled",
		`UPDATE document SET state='ready', state_reason='Analysis cancelled.' WHERE id=? AND state='analysing'`, id)
	return err
}

const analyzeDocumentKind = "analyze_document"

func ResetInterruptedAnalyses(ctx context.Context, database *db.DB) (int64, error) {
	return affected(run(ctx, database, "reset interrupted analyses",
		`UPDATE document SET state='ready', state_reason='Analysis was interrupted. Press Analyze to continue.'
		 WHERE state='analysing' AND NOT `+runner.QueuedJobOfKindForDocument, analyzeDocumentKind))
}

func clearAnalysisParams(ctx context.Context, database *db.DB, subject string) error {
	if err := runner.ClearParams(ctx, database, analyzeDocumentKind, subject); err != nil {
		return fmt.Errorf("candidate: drop saved analysis: %w", err)
	}
	return nil
}

func EvidenceDocuments(ctx context.Context, database *db.DB, account int64) ([]string, error) {
	return queryAll(ctx, database, "evidence documents", `SELECT text FROM document WHERE evidence=1 AND state='ready' AND account=? ORDER BY id`, func(r rowScanner) (string, error) {
		var text string
		err := r.Scan(&text)
		return text, err
	}, account)
}

func selectEvidenceRows(ctx context.Context, database *db.DB, account int64) ([]evidenceRow, error) {
	return queryAll(ctx, database, "evidence signature", `SELECT id, state, char_count FROM document WHERE evidence=1 AND account=? ORDER BY id`, func(r rowScanner) (evidenceRow, error) {
		var e evidenceRow
		err := r.Scan(&e.id, &e.state, &e.chars)
		return e, err
	}, account)
}

func selectAnsweredProposalKeys(ctx context.Context, tx *sql.Tx, docID int64) ([]RawFact, error) {
	return queryAll(ctx, tx, "answered proposals", `SELECT field, value FROM proposal WHERE document_id=? AND to_review=0`, func(r rowScanner) (RawFact, error) {
		var k RawFact
		err := r.Scan(&k.Field, &k.Value)
		return k, err
	}, docID)
}

func deleteReviewProposals(ctx context.Context, tx *sql.Tx, docID int64) error {
	_, err := run(ctx, tx, "clear proposals", `DELETE FROM proposal WHERE document_id=? AND to_review=1`, docID)
	return err
}

func insertProposal(ctx context.Context, tx *sql.Tx, docID int64, f RawFact, now string) error {
	_, err := run(ctx, tx, "insert proposal",
		`INSERT INTO proposal (document_id, field, value, quote, to_review, created_at) VALUES (?, ?, ?, ?, 1, ?)`,
		docID, f.Field, f.Value, f.Quote, now)
	return err
}

func selectProposalsToReview(ctx context.Context, database *db.DB, account int64) ([]ProposalItem, error) {
	return queryAll(ctx, database, "list proposals", `
		SELECT p.id, p.document_id, d.name, p.field, p.value, p.quote, p.created_at
		FROM proposal p
		JOIN document d ON d.id = p.document_id
		WHERE p.to_review = 1 AND d.account = ?
		ORDER BY p.id DESC`, func(r rowScanner) (ProposalItem, error) {
		var it ProposalItem
		err := r.Scan(&it.ID, &it.DocumentID, &it.DocumentName, &it.Field, &it.Value, &it.Quote, &it.CreatedAt)
		return it, err
	}, account)
}

func loadWaitingProposal(ctx context.Context, database *db.DB, account, id int64) (waitingProposal, error) {
	p := waitingProposal{id: id}
	var toReview int
	err := lookup(database.QueryRowContext(ctx, `SELECT p.field, p.value, p.to_review FROM proposal p JOIN document d ON d.id=p.document_id WHERE p.id=? AND d.account=?`, id, account).Scan(&p.field, &p.value, &toReview), "load proposal", apperr.NotFound{Message: "Suggestion not found."})
	if err == nil && toReview == 0 {
		err = apperr.Conflict{Message: "This suggestion was already answered."}
	}
	return p, err
}

func markAnswered(ctx context.Context, x execer, id int64) error {
	n, err := affected(run(ctx, x, "answer proposal", `UPDATE proposal SET to_review=0 WHERE id=? AND to_review=1`, id))
	if err == nil && n != 1 {
		return apperr.Conflict{Message: "This suggestion was already answered."}
	}
	return err
}
