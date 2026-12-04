package inbox

type Reason struct {
	Code    string
	Label   string
	Tip     string
	From    []Stage
	Signals []string
}

var Reasons = []Reason{
	{Code: "title", Label: "Title", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"role_mismatch"}},
	{Code: "seniority", Label: "Seniority", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"experience_mismatch"}},
	{Code: "requirements", Label: "Requirements", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"requirements_low"}},
	{Code: "terms", Label: "Terms", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"pay_below_minimum", "remote_unavailable", "timezone_mismatch", "location_mismatch", "hours_mismatch", "engagement_mismatch"}},
	{Code: "company", Label: "Company", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"company_seen_before"}},
	{Code: "closed", Label: "Closed or outdated", From: []Stage{StageShortlist}},
	{Code: "not_interested", Label: "Not interested"},
	{Code: "not_qualified", Label: "I don't qualify"},
}

func reasonLabel(code string) string {
	for _, r := range Reasons {
		if r.Code == code {
			return r.Label
		}
	}
	return ""
}

func isLegacyCode(code string) bool {
	for _, r := range Reasons {
		if r.Code == code && len(r.From) == 0 {
			return true
		}
	}
	return false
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
