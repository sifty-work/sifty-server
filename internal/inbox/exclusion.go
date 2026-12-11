package inbox

import (
	"context"
	"strings"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/listing"
)

type exclRow struct {
	id          int64
	kind, value string
}

func normFor(kind, value string) string {
	if kind == "company" {
		return strings.TrimSuffix(listing.Identity(value, ""), "|")
	}
	return strings.ToLower(strings.TrimSpace(value))
}

func addExclusion(ctx context.Context, database *db.DB, account int64, kind, value string, profileID int64) ([]exclRow, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return nil, apperr.Invalid{Message: "Value must not be empty."}
	}
	if len([]rune(value)) > 200 {
		return nil, apperr.Invalid{Message: "Value must be at most 200 characters."}
	}
	if kind != "word" && kind != "company" {
		return nil, apperr.Invalid{Message: "Kind must be word or company."}
	}
	if kind == "company" && profileID != 0 {
		return nil, apperr.Invalid{Message: "Company exclusions apply to all profiles."}
	}
	if profileID != 0 {
		if _, err := resolveProfile(ctx, database, profileID); err != nil {
			return nil, err
		}
	}
	if err := insertExclusion(ctx, database, account, kind, value, normFor(kind, value), profileID); err != nil {
		return nil, err
	}
	return queryExclusions(ctx, database, account, profileID)
}

func removeExclusion(ctx context.Context, database *db.DB, account, id, profileID int64) ([]exclRow, error) {
	if err := deleteExclusion(ctx, database, account, id); err != nil {
		return nil, err
	}
	return queryExclusions(ctx, database, account, profileID)
}

func previewCount(ctx context.Context, database *db.DB, account int64, kind, value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" || (kind != "word" && kind != "company") {
		return 0, nil
	}
	before, after, err := previewExclusion(ctx, database, account, kind, value, normFor(kind, value))
	if err != nil {
		return 0, err
	}
	return before - after, nil
}

type ExclusionKind string

const (
	KindWord    ExclusionKind = "word"
	KindCompany ExclusionKind = "company"
)

type Exclusion struct {
	ID    int64         `json:"id"`
	Kind  ExclusionKind `json:"kind"`
	Value string        `json:"value"`
	Scope string        `json:"scope"`
}

type ExclusionsResp struct {
	Exclusions []Exclusion `json:"exclusions"`
}

func toExclusionsResp(rows []exclRow, profileID int64) ExclusionsResp {
	list := make([]Exclusion, len(rows))
	scope := "All profiles"
	if profileID != 0 {
		scope = "This profile"
	}
	for i, r := range rows {
		list[i] = Exclusion{ID: r.id, Kind: ExclusionKind(r.kind), Value: r.value, Scope: scope}
	}
	return ExclusionsResp{Exclusions: list}
}
