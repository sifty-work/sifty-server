package main

import (
	"context"
	"strconv"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

type memberModel struct {
	source   modelSource
	kind     string
	class    string
	vacancy  []int64
	database *db.DB
}

func (m memberModel) Complete(ctx context.Context, r models.Request) (models.Response, error) {
	account := server.Account(ctx)
	if err := auth.MayUseModels(ctx, m.database, account); err != nil {
		return models.Response{}, err
	}
	return m.source.ForAccount(m.kind, m.class, account, m.vacancy...).Complete(ctx, r)
}

func jobAccount(ctx context.Context, database *db.DB, kind, subject string) (int64, error) {
	switch kind {
	case formread.AnswerKind:
		account, _, err := formread.ParseJobSubject(subject)
		return account, err
	case "classify_facts":
		return strconv.ParseInt(subject, 10, 64)
	case shortlistcheck.Kind:
		profile, _, _ := shortlistcheck.ParseSubject(subject)
		return candidate.ProfileAccount(ctx, database, profile)
	case "analyze_document":
		id, _ := strconv.ParseInt(subject, 10, 64)
		_, account, _, err := candidate.DocumentText(ctx, database, id)
		return account, err
	}
	return 0, nil
}

func mayQueue(ctx context.Context, database *db.DB, kind, subject string) error {
	account, err := jobAccount(ctx, database, kind, subject)
	if err != nil || account == 0 {
		return err
	}
	return auth.MayUseModels(ctx, database, account)
}

