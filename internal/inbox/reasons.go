package inbox

import "slices"

type Reason struct {
	Code    string
	Label   string
	Tip     string
	From    []Stage
	Legacy  bool
	Signals []string
}

const companySeenBefore = "company_seen_before"

var reasons = []Reason{
	{Code: "title", Label: "Title", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"role"}},
	{Code: "seniority", Label: "Seniority", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"experience"}},
	{Code: "skills", Label: "Skills", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"requirements", "languages"}},
	{Code: "other_details", Label: "Other details", Tip: "Something under Other details on the vacancy page doesn't fit you.", From: []Stage{StageInbox, StageShortlist}},
	{Code: "requirements", Label: "Requirements", Legacy: true},
	{Code: "terms", Label: "Terms", From: []Stage{StageInbox, StageShortlist}, Signals: []string{"money", "time_zone", "location", "work_mode", "engagement", "hours", "remote_restriction"}},
	{Code: "company", Label: "Company", From: []Stage{StageInbox, StageShortlist}, Signals: []string{companySeenBefore}},
	{Code: "closed", Label: "Closed or outdated", From: []Stage{StageShortlist}},
	{Code: "not_found", Label: "Can't find the listing", Tip: "The link is dead, or the site needs a sign-in or payment", From: []Stage{StageInbox, StageShortlist}},
	{Code: "not_interested", Label: "Not interested", Legacy: true},
	{Code: "not_qualified", Label: "I don't qualify", Legacy: true},
	{Code: "not_suitable", Label: "Not suitable", Legacy: true},
}

var Outcomes = []string{"accepted", "adjusted", "own"}

func reasonByCode(code string) (Reason, bool) {
	i := slices.IndexFunc(reasons, func(r Reason) bool { return r.Code == code })
	if i < 0 {
		return Reason{}, false
	}
	return reasons[i], true
}

func (r Reason) offeredIn(stage Stage) bool {
	return !r.Legacy && slices.Contains(r.From, stage)
}

func CurrentCodes() []string {
	var out []string
	for _, r := range reasons {
		if !r.Legacy {
			out = append(out, r.Code)
		}
	}
	return out
}
