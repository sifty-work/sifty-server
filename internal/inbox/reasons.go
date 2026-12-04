package inbox

import "github.com/sifty-works/sifty-server/internal/fit"

type Reason struct {
	Code    string
	Label   string
	Tip     string
	From    []Stage
	Signals []string
}

var Reasons = []Reason{
	{Code: "title", Label: "Title", From: []Stage{StageInbox, StageShortlist}, Signals: []string{fit.SigRoleMismatch}},
	{Code: "seniority", Label: "Seniority", From: []Stage{StageInbox, StageShortlist}, Signals: []string{fit.SigExperienceMismatch}},
	{Code: "requirements", Label: "Requirements", From: []Stage{StageInbox, StageShortlist}, Signals: []string{fit.SigRequirementsLow, fit.SigLanguageMismatch}},
	{Code: "terms", Label: "Terms", From: []Stage{StageInbox, StageShortlist}, Signals: []string{fit.SigPayBelowMinimum, fit.SigRemoteUnavailable, fit.SigTimezoneMismatch, fit.SigLocationMismatch, fit.SigHoursMismatch, fit.SigEngagementMismatch, fit.SigWorkModeMismatch}},
	{Code: "company", Label: "Company", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"company_seen_before"}},
	{Code: "closed", Label: "Closed or outdated", From: []Stage{StageShortlist}},
	{Code: "not_found", Label: "Can't find the listing", Tip: "The link is dead, or the site needs a sign-in or payment", From: []Stage{StageInbox, StageShortlist}},
	{Code: "not_interested", Label: "Not interested"},
	{Code: "not_qualified", Label: "I don't qualify"},
	{Code: "not_suitable", Label: "Not suitable"},
}

func labelFor(code string) string {
	for _, r := range Reasons {
		if r.Code == code {
			return r.Label
		}
	}
	return ""
}

func reasonFromStage(code string, stage Stage) bool {
	for _, r := range Reasons {
		if r.Code == code {
			for _, s := range r.From {
				if s == stage {
					return true
				}
			}
			return false
		}
	}
	return false
}
