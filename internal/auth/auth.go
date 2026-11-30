package auth

import (
	"context"
	"time"
)

type Account struct {
	ID    int64
	Login string
}

type Accounts interface {
	Add(ctx context.Context, login, password string, now time.Time) error
	SetPassword(ctx context.Context, login, password string) error
	SignIn(ctx context.Context, login, password, address string, now time.Time) (string, error)
	Lookup(ctx context.Context, token string, now time.Time) (Account, bool, error)
	SignOut(ctx context.Context, token string) error
}
