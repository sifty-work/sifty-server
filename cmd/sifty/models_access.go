package main

import (
	"context"
	"strconv"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/runner"
	"github.com/sifty-works/sifty-server/internal/server"
	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

func jobAccount(ctx context.Context, database *db.DB, kind, subject string) (int64, error) {
	switch kind {
	case formread.AnswerKind:
		account, _, err := runner.ParseJobSubject(subject)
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

func ownModelOf(database *db.DB) func(context.Context, int64) (bool, error) {
	return func(ctx context.Context, account int64) (bool, error) {
		return auth.HasOwnModel(ctx, database, account)
	}
}

func mayQueue(ctx context.Context, database *db.DB, ownModel func(context.Context, int64) (bool, error), kind, subject string) error {
	account, err := jobAccount(ctx, database, kind, subject)
	if err != nil || account == 0 {
		return err
	}
	has, err := ownModel(ctx, account)
	if err != nil {
		return err
	}
	if !has {
		return apperr.Forbidden{Message: models.NoKeyText}
	}
	return nil
}

type memberModel struct {
	source  modelSource
	kind    string
	class   string
	vacancy []int64
}

func (m memberModel) Complete(ctx context.Context, r models.Request) (models.Response, error) {
	return m.source.ForAccount(m.kind, m.class, server.Account(ctx), m.vacancy...).Complete(ctx, r)
}
