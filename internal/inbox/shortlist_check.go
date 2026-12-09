package inbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fit"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

type CheckAnswer struct {
	Index       int      `json:"index"`
	Requirement string   `json:"requirement"`
	Skills      []string `json:"skills,omitempty"`
	Verdict     string   `json:"verdict"`
	Reason      string   `json:"reason"`
	Excerpt     string   `json:"excerpt"`
}

type CheckView struct {
	Answers  []CheckAnswer `json:"answers"`
	Made     string        `json:"made,omitempty"`
	Outdated bool          `json:"outdated"`
	Note     string        `json:"note,omitempty"`
	State    string        `json:"state,omitempty"`
	Active   bool          `json:"active"`
	Retry    bool          `json:"retry"`
}

type CheckRetryReq struct {
	Profile int64 `json:"profile"`
}

type checkState struct {
	stored   shortlistcheck.Stored
	have     bool
	current  bool
	shown    bool
	jobID    int64
	jobState string
	jobError string
	refused  string
}

func loadCheck(ctx context.Context, database *db.DB, enqueue func(kind, subject string) (int64, error),
	profileID, vacancyID int64, stage string, force bool) (checkState, error) {

	var cs checkState
	if stage == string(StageInbox) {
		return cs, nil
	}
	digest, err := shortlistcheck.Digest(ctx, database, profileID, vacancyID)
	if err != nil {
		return cs, err
	}
	if cs.stored, cs.have, err = shortlistcheck.Load(ctx, database, profileID, vacancyID); err != nil {
		return cs, err
	}
	cs.current = cs.have && cs.stored.Digest == digest
	subject := shortlistcheck.Subject(profileID, vacancyID)
	err = database.QueryRowContext(ctx,
		`SELECT id, state, error FROM job WHERE kind=? AND subject=? ORDER BY id DESC LIMIT 1`,
		shortlistcheck.Kind, subject).Scan(&cs.jobID, &cs.jobState, &cs.jobError)
	if err != nil && err != sql.ErrNoRows {
		return cs, fmt.Errorf("inbox: check job: %w", err)
	}
	active := cs.jobState == "queued" || cs.jobState == "running"
	failed := cs.jobState == "failed" || cs.jobState == "interrupted"
	owed := stage == string(StageShortlist) || cs.have
	cs.shown = cs.have || (owed && !cs.current)
	if cs.current || !owed || enqueue == nil || cs.jobState == "running" || (failed && !force) {
		return cs, nil
	}
	if listed, err := Listed(ctx, database, vacancyID); err != nil || !(listed || force) {
		if err == nil {
			cs.refused = "This role is no longer on the site, so it is not checked."
		}
		return cs, err
	}
	id, err := enqueue(shortlistcheck.Kind, subject)
	var explained runner.Explained
	var forbidden apperr.Forbidden
	switch {
	case errors.As(err, &forbidden):
		if force {
			return cs, err
		}
		cs.refused = forbidden.Message
	case errors.As(err, &explained):
		if !active {
			cs.refused = explained.Sentence()
		}
	case err != nil:
		return cs, err
	case !active:
		cs.jobID, cs.jobState, cs.jobError = id, "queued", ""
	}
	return cs, nil
}

func (cs checkState) requirementsMet(f fit.Fit) string {
	total := len(f.Requirements) + len(f.Skills)
	if !cs.current || total == 0 {
		return ""
	}
	open := f.Open()
	answered := map[string]bool{}
	for _, a := range cs.stored.Check.Answers {
		if l, ok := shortlistcheck.FindLine(open, a.Requirement); ok && a.Verdict == "✓" {
			answered[l.Text] = true
		}
	}
	met := 0
	for _, l := range f.Requirements {
		if l.Verdict == "✓" || l.Verdict == "?" && answered[l.Text] {
			met++
		}
	}
	for _, e := range f.Skills {
		if e.Verdict == "✓" || e.Verdict == "?" && answered[e.Lines[0]] {
			met++
		}
	}
	return fmt.Sprintf("%d of %d requirements met", met, total)
}

func (cs checkState) view(open []fit.Open, queue []int64, now time.Time) *CheckView {
	if !cs.shown {
		return nil
	}
	v := &CheckView{Answers: []CheckAnswer{}}
	for _, a := range cs.stored.Check.Answers {
		if l, ok := shortlistcheck.FindLine(open, a.Requirement); ok {
			v.Answers = append(v.Answers, CheckAnswer{l.Index, l.Text, l.Skills, a.Verdict, a.Reason, a.Excerpt})
		}
	}
	if cs.have {
		v.Made = cs.stored.Made.In(now.Location()).Format("2 Jan 2006")
	}
	if cs.current {
		if len(v.Answers) == 0 {
			v.State = "Nothing in your data decides these requirements."
		}
		return v
	}
	v.Active = cs.jobState == "queued" || cs.jobState == "running"
	v.Outdated = cs.have
	if v.Outdated {
		v.Note = "Based on your data of " + v.Made
	}
	switch {
	case cs.refused != "":
		v.State = cs.refused
	case cs.jobState == "running":
		v.State = "Checking…"
	case cs.jobState == "queued":
		v.State = fmt.Sprintf("Waiting for the model: %d ahead", max(slices.Index(queue, cs.jobID), 0))
	case cs.jobState == "failed" || cs.jobState == "interrupted":
		reason := cs.jobError
		if reason == "" {
			reason = cs.jobState
		}
		v.State, v.Retry = "Check failed: "+reason, true
	}
	return v
}

func retryCheck(ctx context.Context, database *db.DB, enqueue func(kind, subject string) (int64, error), profileID, vacancyID int64) error {
	var stage string
	err := database.QueryRowContext(ctx, `SELECT stage FROM decision WHERE profile=? AND vacancy=?`, profileID, vacancyID).Scan(&stage)
	if err == sql.ErrNoRows {
		return apperr.Conflict{Message: "The role is not shortlisted."}
	}
	if err != nil {
		return fmt.Errorf("inbox: check retry: %w", err)
	}
	_, err = loadCheck(ctx, database, enqueue, profileID, vacancyID, stage, true)
	return err
}

func QueueDueChecks(ctx context.Context, database *db.DB, ownModel func(context.Context, int64) bool, enqueue func(kind, subject string) (int64, error)) error {
	rows, err := database.QueryContext(ctx, `SELECT d.profile, d.vacancy, p.account FROM decision d JOIN profile p ON p.id = d.profile WHERE d.stage=? AND p.account IS NOT NULL`, StageShortlist)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p, v, account int64
		if err = rows.Scan(&p, &v, &account); err == nil && ownModel(ctx, account) {
			_, err = loadCheck(ctx, database, enqueue, p, v, string(StageShortlist), false)
		}
		if err != nil {
			return err
		}
	}
	return rows.Err()
}

func Listed(ctx context.Context, database *db.DB, vacancyID int64) (bool, error) {
	var unlisted bool
	err := database.QueryRowContext(ctx, `SELECT `+unlistedSQL+` FROM vacancy v WHERE v.id=?`, vacancyID).Scan(&unlisted)
	return !unlisted, err
}
