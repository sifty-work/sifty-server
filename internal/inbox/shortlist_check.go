package inbox

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/catalog"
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
	version, found, err := catalog.VacancyVersion(ctx, database, vacancyID)
	if err == nil && !found {
		err = fmt.Errorf("inbox: check: vacancy %d is missing", vacancyID)
	}
	if err != nil {
		return cs, err
	}
	digest, err := shortlistcheck.Digest(ctx, database, profileID, vacancyID, version)
	if err != nil {
		return cs, err
	}
	if cs.stored, cs.have, err = shortlistcheck.Load(ctx, database, profileID, vacancyID); err != nil {
		return cs, err
	}
	cs.current = cs.have && cs.stored.Digest == digest
	subject := shortlistcheck.Subject(profileID, vacancyID)
	cs.jobID, cs.jobState, cs.jobError, err = runner.LatestID(ctx, database, shortlistcheck.Kind, subject)
	if err != nil {
		return cs, fmt.Errorf("inbox: check job: %w", err)
	}
	active := cs.jobState == "queued" || cs.jobState == "running"
	failed := cs.jobState == "failed" || cs.jobState == "interrupted"
	owed := stage == string(StageShortlist) || cs.have
	cs.shown = cs.have || (owed && !cs.current)
	if cs.current || !owed || enqueue == nil || cs.jobState == "running" || (failed && !force) {
		return cs, nil
	}
	if listed, err := catalog.Listed(ctx, database, vacancyID); err != nil || !(listed || force) {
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
	stage, found, err := storedStage(ctx, database, profileID, vacancyID)
	if err != nil {
		return err
	}
	if !found {
		return apperr.Conflict{Message: "The role is not shortlisted."}
	}
	_, err = loadCheck(ctx, database, enqueue, profileID, vacancyID, stage, true)
	return err
}

func QueueDueChecks(ctx context.Context, database *db.DB, ownModel func(context.Context, int64) bool, enqueue func(kind, subject string) (int64, error)) error {
	return eachShortlisted(ctx, database, func(profile, vacancy, account int64) error {
		if !ownModel(ctx, account) {
			return nil
		}
		_, err := loadCheck(ctx, database, enqueue, profile, vacancy, string(StageShortlist), false)
		return err
	})
}
