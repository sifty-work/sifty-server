package formread

import (
	"cmp"
	"context"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/runner"
)

const Recheck = `"recheck"`

type ApplicationView struct {
	State  string  `json:"state"`
	Text   string  `json:"text"`
	System string  `json:"system"`
	Action string  `json:"action"`
	Email  string  `json:"email"`
	Fields []Field `json:"fields"`
}

func ViewOf(ctx context.Context, database *db.DB, account, vacancy int64, searching bool) (ApplicationView, error) {
	stored, have, err := Load(ctx, database, account, vacancy)
	if err != nil {
		return ApplicationView{}, err
	}
	job, failure, err := runner.Latest(ctx, database, Kind, JobSubject(account, vacancy))
	if err != nil {
		return ApplicationView{}, err
	}
	if job == "" && searching {
		job = "running"
	}
	params, err := runner.LatestParams(ctx, database, Kind, JobSubject(account, vacancy))
	if err != nil {
		return ApplicationView{}, err
	}
	var answerJobID int64
	var answerJob, answerFailure string
	if stored.State == StateRead && stored.System == SystemPage {
		answerJobID, answerJob, answerFailure, err = runner.LatestJob(ctx, database, AnswerKind, JobSubject(account, vacancy))
		if err != nil {
			return ApplicationView{}, err
		}
	}
	v := ApplicationView{System: stored.System, Fields: []Field{}}
	if stored.State == StateRead {
		v.Fields = stored.Fields
		if err := attachVersions(ctx, database, stored.ID, v.Fields); err != nil {
			return ApplicationView{}, err
		}
	}
	switch {
	case (job == "queued" || job == "running") && stored.FromSite():
		v.State, v.Text = "checking", "Checking the form for changes…"
	case job == "queued" || job == "running":
		v.State, v.Text = "reading", "Reading the application form…"
	case job == "failed" && params == Recheck && stored.FromSite():
		v.State, v.Text, v.Action = "unchecked", "Could not check the form for changes: "+failure, "Retry preparation"
	case job == "failed" || job == "interrupted":
		v.State, v.Text, v.Action = "failed", cmp.Or(failure, "Reading the form was interrupted."), "Retry preparation"
	case stored.FromSite() && stored.Reason != "":
		v.State, v.Text = "unchecked", "Could not check the form for changes: "+stored.Reason
	case have && stored.State == StateRead && (answerJob == "queued" || answerJob == "running"):
		v.State, v.Text = "answering", "Preparing answers…"
	case have && stored.State == StateRead && answerJob == "interrupted":
		v.State, v.Text, v.Action = "unchecked", "Preparing answers was interrupted.", "Retry preparation"
	case have && stored.State == StateRead && answerJob == "failed":
		text := "Could not prepare answers: " + answerFailure
		if answerFailure == "" {
			text = fmt.Sprintf("Failed; the log has the details under job #%d", answerJobID)
		}
		v.State, v.Text, v.Action = "unchecked", text, "Retry preparation"
	case have && stored.State == StateRead && stored.System == SystemEmail:
		v.State = "email"
	case have && stored.State == StateRead:
		v.State = "ready"
	case have && stored.State == StateEmpty:
		v.State, v.Text, v.Action = "empty", "No questions to answer", "Apply directly"
	case have && stored.State == StateClosed:
		v.State, v.Text, v.Action = "closed", "This posting is closed", "Apply directly"
	case have && stored.State == StateUnreadable:
		v.State, v.Text, v.Action = "unreadable", "The "+stored.System+" form could not be read", "Paste the form"
	default:
		v.State, v.Text, v.Action = "unsupported", "This site's form can't be read here", "Paste the form"
	}
	return v, nil
}
