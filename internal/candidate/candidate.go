package candidate

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
	"github.com/sifty-works/sifty-server/internal/text"
)

type ProfileData struct {
	Name              string        `json:"name"`
	Headline          string        `json:"headline,omitempty"`
	TargetRoles       []string      `json:"targetRoles,omitempty"`
	Keywords          []string      `json:"keywords,omitempty"`
	AllOf             []string      `json:"allOf,omitempty"`
	Compensation      *Compensation `json:"compensation,omitempty"`
	EngagementType    Buckets       `json:"engagementType"`
	WorkingTime       Buckets       `json:"workingTime"`
	Hours             *Hours        `json:"hours,omitempty"`
	WorkMode          Buckets       `json:"workMode"`
	Domain            Buckets       `json:"domain"`
	Locations         PlaceBuckets  `json:"locations"`
	Relocation        string        `json:"relocation,omitempty"`
	RelocationPlaces  []string      `json:"relocationPlaces,omitempty"`
	TimeZones         []string      `json:"timeZones,omitempty"`
	OtherRequirements string        `json:"otherRequirements,omitempty"`
}

func Effective(p, base ProfileData) ProfileData {
	out := p
	if out.Compensation == nil {
		out.Compensation = base.Compensation
	}
	if out.EngagementType.IsZero() {
		out.EngagementType = base.EngagementType
	}
	if out.WorkingTime.IsZero() {
		out.WorkingTime = base.WorkingTime
	}
	if out.Hours == nil {
		out.Hours = base.Hours
	}
	if out.WorkMode.IsZero() {
		out.WorkMode = base.WorkMode
	}
	if out.Locations.IsZero() {
		out.Locations = base.Locations
	}
	if out.Domain.IsZero() {
		out.Domain = base.Domain
	}
	return out
}

type GoalsView struct {
	TargetRoles    []string
	Compensation   *Compensation
	EngagementType Buckets
	WorkingTime    Buckets
	WorkMode       Buckets
	TimeZones      []string
	Hours          *Hours
	Locations      PlaceBuckets
	Domain         Buckets
	Relocation     string
	RelocateTo     []string
}

func Goals(p ProfileData) GoalsView {
	return GoalsView{p.TargetRoles, p.Compensation, p.EngagementType, p.WorkingTime, p.WorkMode, p.TimeZones, p.Hours, p.Locations, p.Domain, p.Relocation, p.RelocationPlaces}
}

func InheritedFields(p, base ProfileData) []string {
	var out []string
	add := func(own, inherited bool, name string) {
		if own && inherited {
			out = append(out, name)
		}
	}
	add(p.Compensation == nil, base.Compensation != nil, "compensation")
	add(p.EngagementType.IsZero(), !base.EngagementType.IsZero(), "engagementType")
	add(p.WorkingTime.IsZero(), !base.WorkingTime.IsZero(), "workingTime")
	add(p.Hours == nil, base.Hours != nil, "hours")
	add(p.WorkMode.IsZero(), !base.WorkMode.IsZero(), "workMode")
	add(p.Locations.IsZero(), !base.Locations.IsZero(), "locations")
	add(p.Domain.IsZero(), !base.Domain.IsZero(), "domain")
	return out
}

type Profile struct {
	TargetRoles []string
	Keywords    []string
	AllOf       []string
}

type Filter struct {
	SQL  string
	Args []any
}

func Visibility(p Profile, match TextMatch) Filter {
	return VisibilityAfter(p, 0, match)
}

func VisibilityAfter(p Profile, after int64, match TextMatch) Filter {
	role, term := Clauses(after, match)
	return VisibilityWith(p, role, term)
}

func VisibilityWith(p Profile, role, term func(string) (string, []any)) Filter {
	hasRoles := len(p.TargetRoles) > 0
	hasKeywords := len(p.Keywords) > 0

	if !hasRoles && !hasKeywords {
		return Filter{SQL: "1=0"}
	}

	var clauses []string
	var args []any

	if hasRoles {
		parts := make([]string, 0, len(p.TargetRoles))
		for _, r := range p.TargetRoles {
			r = strings.TrimSpace(r)
			if r == "" {
				continue
			}
			part, roleArgs := role(r)
			parts = append(parts, part)
			args = append(args, roleArgs...)
		}
		if len(parts) > 0 {
			clauses = append(clauses, "("+strings.Join(parts, " OR ")+")")
		}
	}

	if hasKeywords {
		parts := make([]string, 0, len(p.Keywords))
		for _, kw := range p.Keywords {
			kw = strings.TrimSpace(kw)
			if kw == "" {
				continue
			}
			part, kwArgs := term(kw)
			parts = append(parts, part)
			args = append(args, kwArgs...)
		}
		if len(parts) > 0 {
			clauses = append(clauses, "("+strings.Join(parts, " OR ")+")")
		}
	}

	for _, t := range p.AllOf {
		t = strings.TrimSpace(t)
		if t == "" {
			continue
		}
		part, termArgs := term(t)
		clauses = append(clauses, part)
		args = append(args, termArgs...)
	}

	if len(clauses) == 0 {
		return Filter{SQL: "1=0"}
	}
	return Filter{SQL: strings.Join(clauses, " AND "), Args: args}
}

func NormalizeProfileData(pd *ProfileData) {
	pd.Compensation = normalizeCompensation(pd.Compensation)
	pd.Hours = normalizeHours(pd.Hours)
	if pd.Relocation != "places" {
		pd.RelocationPlaces = nil
	}
}

func NormalizeMeData(me *MeData) {
	me.Availability = normalizeAvailability(me.Availability)
	me.CurrentLocation = normalizeLocation(me.CurrentLocation)
}

func normalizeCompensation(c *Compensation) *Compensation {
	if c == nil {
		return nil
	}
	c.DayRates = normalizeDayRates(c.DayRates)
	if c.CashMin == nil && c.CashTarget == nil && c.EquityOnTop == nil &&
		c.DayRates == nil && c.Currency == "" && c.GrossNet == "" && c.Period == "" && c.Crypto == "" {
		return nil
	}
	return c
}

func normalizeDayRates(dr *DayRates) *DayRates {
	if dr == nil {
		return nil
	}
	if dr.Min == nil && dr.Target == nil && dr.Currency == "" {
		return nil
	}
	return dr
}

func normalizeHours(h *Hours) *Hours {
	if h == nil {
		return nil
	}
	if h.Weekly == nil && h.WeeklyMin == nil && h.WeeklyMax == nil {
		return nil
	}
	return h
}

func normalizeAvailability(a *Availability) *Availability {
	if a == nil {
		return nil
	}
	if a.NoticeValue == nil && a.NoticeUnit == "" && a.StartDate == "" {
		return nil
	}
	return a
}

func normalizeLocation(l *Location) *Location {
	if l == nil {
		return nil
	}
	if l.Country == "" && l.City == "" {
		return nil
	}
	return l
}

func Clauses(after int64, match TextMatch) (role, term func(string) (string, []any)) {
	return func(r string) (string, []any) { return formsClause("title", r, after, match) },
		func(t string) (string, []any) { return formsClause("{title tags text}", t, after, match) }
}

func formsClause(columns, term string, after int64, match TextMatch) (string, []any) {
	words := strings.Fields(listing.FTSNorm(term))
	if len(words) == 0 {
		return "1=0", nil
	}
	head := strings.Join(words[:len(words)-1], " ")
	if head != "" {
		head += " "
	}
	last := words[len(words)-1]
	forms := []string{last}
	if takesForms(term) {
		forms = wordForms(last)
	}
	phrases := make([]string, len(forms))
	for i, form := range forms {
		phrases[i] = `" ` + head + form + ` "`
	}
	matchArg := columns + ": (" + strings.Join(phrases, " OR ") + ")"
	return match(matchArg, after)
}

func takesForms(term string) bool {
	words := strings.FieldsFunc(term, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return false
	}
	runes := []rune(words[len(words)-1])
	if len(runes) <= 2 {
		return false
	}
	for _, r := range runes[1:] {
		if unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

func wordForms(w string) []string {
	forms := []string{w}
	sibilant := hasAnySuffix(w, "s", "x", "z", "ch", "sh")
	if utf8.RuneCountInString(w) < 5 || !strings.HasSuffix(w, "s") || hasAnySuffix(w, "ss", "us", "is", "os") {
		if sibilant {
			return append(forms, w+"es")
		}
		return append(forms, w+"s")
	}
	forms = append(forms, w[:len(w)-1])
	if strings.HasSuffix(w, "es") && hasAnySuffix(w[:len(w)-2], "s", "x", "z", "ch", "sh") {
		forms = append(forms, w[:len(w)-2])
	}
	return forms
}

func hasAnySuffix(w string, suffixes ...string) bool {
	for _, s := range suffixes {
		if strings.HasSuffix(w, s) {
			return true
		}
	}
	return false
}

func LoadMe(ctx context.Context, q rower, account int64) (MeData, error) {
	dataJSON, found, err := selectMe(ctx, q, account)
	if err != nil {
		return MeData{}, err
	}
	if !found {
		return MeData{}, nil
	}
	var me MeData
	if err := json.Unmarshal([]byte(dataJSON), &me); err != nil {
		return MeData{}, fmt.Errorf("candidate: decode me: %w", err)
	}
	return me, nil
}

func SaveMe(ctx context.Context, x execer, account int64, me MeData) error {
	NormalizeMeData(&me)
	data, err := json.Marshal(me)
	if err != nil {
		return fmt.Errorf("candidate: encode me: %w", err)
	}
	return upsertMe(ctx, x, account, string(data))
}

func ActiveProfileID(ctx context.Context, database *db.DB, account int64) (int64, error) {
	id, ok, err := selectActiveProfileSetting(ctx, database, account)
	if err != nil {
		return 0, err
	}
	if ok {
		return id, nil
	}
	return firstProfileID(ctx, database, account)
}

func LoadProfileData(ctx context.Context, database *db.DB, account, id int64) (ProfileData, error) {
	dataJSON, err := selectProfileData(ctx, database, account, id)
	if err != nil {
		return ProfileData{}, err
	}
	var pd ProfileData
	if err := json.Unmarshal([]byte(dataJSON), &pd); err != nil {
		return ProfileData{}, fmt.Errorf("candidate: decode profile %d: %w", id, err)
	}
	return pd, nil
}

func saveProfileRow(ctx context.Context, x execer, account, id int64, pd ProfileData) error {
	NormalizeProfileData(&pd)
	data, err := json.Marshal(pd)
	if err != nil {
		return fmt.Errorf("candidate: encode profile %d: %w", id, err)
	}
	return updateProfileData(ctx, x, account, id, string(data))
}

func createProfile(ctx context.Context, database *db.DB, account int64, name string) (int64, ProfileData, error) {
	pd := ProfileData{Name: name}
	data, err := json.Marshal(pd)
	if err != nil {
		return 0, ProfileData{}, fmt.Errorf("candidate: encode new profile: %w", err)
	}
	id, err := insertProfile(ctx, database, account, string(data))
	if err != nil {
		return 0, ProfileData{}, err
	}
	if err := setActiveProfile(ctx, database, account, id); err != nil {
		return 0, ProfileData{}, err
	}
	return id, pd, nil
}

func deleteProfile(ctx context.Context, database *db.DB, owners Owners, account, id int64) error {
	firstID, err := firstProfileID(ctx, database, account)
	if err != nil {
		return err
	}
	if id == firstID {
		return apperr.Invalid{Message: "The first profile cannot be deleted."}
	}
	if _, err := LoadProfileData(ctx, database, account, id); err != nil {
		return err
	}
	tx, err := beginTx(ctx, database)
	if err != nil {
		return fmt.Errorf("candidate: delete profile tx: %w", err)
	}
	defer tx.Rollback()
	if err := deleteProfileCascade(ctx, tx, owners, account, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("candidate: delete profile commit: %w", err)
	}
	activeID, _ := ActiveProfileID(ctx, database, account)
	if activeID == 0 || activeID == id {
		setActiveProfile(ctx, database, account, firstID)
	}
	return nil
}

func listProfiles(ctx context.Context, database *db.DB, account int64) (ProfileListResp, error) {
	activeID, _ := ActiveProfileID(ctx, database, account)
	rows, err := selectProfiles(ctx, database, account)
	if err != nil {
		return ProfileListResp{}, err
	}
	items := []ProfileListItem{}
	for _, r := range rows {
		var pd ProfileData
		json.Unmarshal([]byte(r.data), &pd)
		items = append(items, ProfileListItem{ID: r.id, Name: pd.Name, Active: r.id == activeID})
	}
	return ProfileListResp{Profiles: items}, nil
}

func loadProfileDetail(ctx context.Context, database *db.DB, account, id int64, own ProfileData) (ProfileDetailResp, error) {
	firstID, err := firstProfileID(ctx, database, account)
	if err != nil {
		return ProfileDetailResp{}, err
	}
	firstPD, err := LoadProfileData(ctx, database, account, firstID)
	if err != nil {
		return ProfileDetailResp{}, err
	}
	activeID, _ := ActiveProfileID(ctx, database, account)
	me, _ := LoadMe(ctx, database, account)
	effective := own
	var inherited map[string]InheritedSource
	if id != firstID {
		effective = Effective(own, firstPD)
		for _, f := range InheritedFields(own, firstPD) {
			if inherited == nil {
				inherited = make(map[string]InheritedSource)
			}
			inherited[f] = InheritedSource{ProfileID: firstID, ProfileName: firstPD.Name}
		}
	}
	return ProfileDetailResp{
		ID:        id,
		Name:      own.Name,
		Active:    id == activeID,
		Own:       own,
		Effective: effective,
		Inherited: inherited,
		Headline:  buildHeadline(own, me),
	}, nil
}

func SavedAnswers(ctx context.Context, database *db.DB, owners Owners, account int64) ([]QAItem, error) {
	items, err := selectQAs(ctx, database, account)
	if err != nil {
		return nil, err
	}
	if err := fillQATitles(ctx, owners, items); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(items, func(it QAItem) bool {
		return strings.TrimSpace(it.Answer) == "" || it.Group == ""
	}), nil
}

func listQA(ctx context.Context, database *db.DB, owners Owners, account int64) (QAListResp, error) {
	items, err := selectQAs(ctx, database, account)
	if err != nil {
		return QAListResp{}, err
	}
	if err := fillQATitles(ctx, owners, items); err != nil {
		return QAListResp{}, err
	}
	if items == nil {
		items = []QAItem{}
	}
	return QAListResp{Items: items}, nil
}

func createQA(ctx context.Context, database *db.DB, account int64, req QACreateReq, isSensitive func(string) bool) (QAItem, error) {
	q := strings.TrimSpace(req.Question)
	if q == "" {
		return QAItem{}, apperr.Invalid{Message: "Question must not be empty."}
	}
	if isSensitive(q) {
		return QAItem{}, apperr.Invalid{Message: "Answers to this question are kept in the Sifty extension only."}
	}
	a := strings.TrimSpace(req.Answer)
	now := time.Now().UTC().Format(time.RFC3339)
	id, err := insertQA(ctx, database, account, q, a, "", 0, now)
	if err != nil {
		return QAItem{}, err
	}
	return QAItem{ID: id, Question: q, Answer: a, CreatedAt: now, UpdatedAt: now, Group: text.Key(q)}, nil
}

func SaveQA(ctx context.Context, database *db.DB, account int64, question, answer, company string, vacancy int64, at time.Time) error {
	question, answer = strings.TrimSpace(question), strings.TrimSpace(answer)
	if text.Key(question) == "" || answer == "" {
		return nil
	}
	items, err := selectVacancyQAs(ctx, database, account, vacancy)
	if err != nil {
		return err
	}
	now := at.UTC().Format(time.RFC3339)
	if i := slices.IndexFunc(items, func(it QAItem) bool { return it.Group == text.Key(question) }); i >= 0 {
		it := items[i]
		it.Answer, it.Company, it.UpdatedAt = answer, company, now
		return updateQA(ctx, database, account, it)
	}
	_, err = insertQA(ctx, database, account, question, answer, company, vacancy, now)
	return err
}

func SaidItems(ctx context.Context, database *db.DB, owners Owners, account, vacancy int64, states ...string) ([]SaidItem, error) {
	if slices.IndexFunc(states, func(s string) bool { return !slices.Contains([]string{"proposed", "kept", "dismissed"}, s) }) >= 0 {
		return nil, apperr.Invalid{Message: "The state is not known."}
	}
	if vacancy != 0 {
		current, err := owners.CurrentVacancy(ctx, vacancy)
		if err != nil {
			return nil, fmt.Errorf("candidate: current vacancy: %w", err)
		}
		vacancy = current
	}
	rows, err := selectSaid(ctx, database, account, vacancy, states)
	if err != nil {
		return nil, err
	}
	return fillSaidTitles(ctx, owners, rows)
}

func PatchSaid(ctx context.Context, database *db.DB, account, id int64, req SaidPatchReq) error {
	var words any
	if req.Text != nil {
		if words = strings.TrimSpace(*req.Text); words == "" {
			return apperr.Invalid{Message: "The fact is empty."}
		}
	}
	if req.State != nil && !slices.Contains([]string{"kept", "dismissed"}, *req.State) {
		return apperr.Invalid{Message: "The state must be kept or dismissed."}
	}
	return updateSaid(ctx, database, account, id, words, req.State)
}

func SaveSaid(ctx context.Context, database *db.DB, account int64, fact, company string, vacancy int64, question string, at time.Time) (SaidItem, error) {
	words := strings.TrimSpace(fact)
	if words == "" {
		return SaidItem{}, apperr.Invalid{Message: "The fact is empty."}
	}
	now := at.UTC().Format(time.RFC3339)
	id, err := insertSaid(ctx, database, account, words, company, vacancy, question, now)
	return SaidItem{ID: id, Text: words, State: "proposed", Company: company, Question: question, CreatedAt: now}, err
}

func patchQA(ctx context.Context, database *db.DB, owners Owners, account int64, req QAPatchReq, isSensitive func(string) bool) (QAItem, error) {
	if req.ID == 0 {
		return QAItem{}, apperr.Invalid{Message: "ID is required."}
	}
	current, err := selectQA(ctx, database, account, req.ID)
	if err != nil {
		return QAItem{}, err
	}
	shown := []QAItem{current}
	if err := fillQATitles(ctx, owners, shown); err != nil {
		return QAItem{}, err
	}
	current = shown[0]
	if req.Question != nil {
		if q := strings.TrimSpace(*req.Question); q != current.Question {
			if isSensitive(q) {
				return QAItem{}, apperr.Invalid{Message: "Answers to this question are kept in the Sifty extension only."}
			}
			current.Question, current.Heading = q, ""
		}
	}
	if req.Answer != nil {
		current.Answer = strings.TrimSpace(*req.Answer)
	}
	if strings.TrimSpace(current.Question) == "" {
		return QAItem{}, apperr.Invalid{Message: "Question must not be empty."}
	}
	current.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
	if err := updateQA(ctx, database, account, current); err != nil {
		return QAItem{}, err
	}
	return current, nil
}

func removeQA(ctx context.Context, database *db.DB, account, id int64) error {
	if id == 0 {
		return apperr.Invalid{Message: "ID is required."}
	}
	return deleteQA(ctx, database, account, id)
}
