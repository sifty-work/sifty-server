package formread

import (
	"cmp"
	"context"

	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/runner"
)

const Recheck = `"recheck"`

const PasteAction = "Paste the form"

type ApplicationView struct {
	State   string  `json:"state"`
	Text    string  `json:"text"`
	System  string  `json:"system"`
	Action  string  `json:"action"`
	Email   string  `json:"email"`
	AddPage bool    `json:"addPage"`
	Fields  []Field `json:"fields"`
}

func ViewOf(ctx context.Context, database *db.DB, account, vacancy int64, searching bool) (ApplicationView, error) {
	stored, have, err := Load(ctx, database, account, vacancy)
	if err != nil {
		return ApplicationView{}, err
	}
	kind := JobKind(stored)
	job, failure, err := runner.Latest(ctx, database, kind, runner.JobSubject(account, vacancy))
	if err != nil {
		return ApplicationView{}, err
	}
	if job == "" && searching {
		job = "running"
	}
	params, err := runner.LatestParams(ctx, database, kind, runner.JobSubject(account, vacancy))
	if err != nil {
		return ApplicationView{}, err
	}
	v := ApplicationView{System: stored.System, Fields: []Field{}}
	if stored.State == StateRead {
		v.Fields = stored.Fields
		if err := attachVersions(ctx, database, stored.ID, v.Fields); err != nil {
			return ApplicationView{}, err
		}
	}
	answering := kind == AnswerKind
	switch {
	case answering && (job == "queued" || job == "running"):
		v.State, v.Text = "answering", "Preparing answers…"
	case answering && job == "interrupted":
		v.State, v.Text, v.Action = "unchecked", "Preparing answers was interrupted.", "Retry preparation"
	case answering && job == "failed":
		v.State, v.Text, v.Action = "unchecked", "Could not prepare answers: "+failure, "Retry preparation"
		if runner.IsGenericSentence(failure) {
			v.Text = failure
		}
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
	case have && stored.State == StateRead && stored.System == SystemEmail:
		v.State = "email"
	case have && stored.State == StateRead:
		v.State = "ready"
		if !stored.FromSite() {
			v.Action = PasteAction
		}
	case have && stored.State == StateEmpty:
		v.State, v.Text, v.Action = "empty", "No questions to answer", "Apply directly"
	case have && stored.State == StateClosed:
		v.State, v.Text, v.Action = "closed", "This posting is closed", "Apply directly"
	case have && stored.State == StateUnreadable:
		v.State, v.Text, v.Action = "unreadable", "The "+stored.System+" form could not be read", PasteAction
	default:
		v.State, v.Text, v.Action = "unsupported", "This site's form can't be read here", PasteAction
	}
	return v, nil
}
