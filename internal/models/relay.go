package models

import (
	"context"
	"database/sql"
	"time"
)

const (
	relayHandOutBackground = 35 * time.Second
	relayHandOutUser       = 20 * time.Second
	relayAnswerBackground  = 5 * time.Minute
	relayAnswerUser        = 55 * time.Second
)

type RelayBroker interface {
	HasPresence(accountID int64) bool
	Park(accountID int64, kind, provider, modelName string, background bool, r Request) (id int64, taken <-chan struct{}, answer <-chan RelayAnswer, err error)
	Cancel(id int64)
}

type RelayAnswer struct {
	Text      string
	InTokens  int
	OutTokens int
	FailClass string
}

type relayModel struct {
	accountID     int64
	kind          string
	provider      string
	modelName     string
	background    bool
	allowPaidBulk bool
	dailyLimit    int
	vacancyID     sql.NullInt64
	broker        RelayBroker
	gate          *Gate
}

func NewRelayModel(accountID int64, kind, provider, modelName string, background, allowPaidBulk bool, dailyLimit int, vacancyID sql.NullInt64, broker RelayBroker, gate *Gate) Model {
	return &relayModel{
		accountID:     accountID,
		kind:          kind,
		provider:      provider,
		modelName:     modelName,
		background:    background,
		allowPaidBulk: allowPaidBulk,
		dailyLimit:    dailyLimit,
		vacancyID:     vacancyID,
		broker:        broker,
		gate:          gate,
	}
}

func (m *relayModel) Complete(ctx context.Context, r Request) (Response, error) {
	if m.background {
		if !m.allowPaidBulk {
			return Response{}, ErrBulkOnPaid
		}
		if m.dailyLimit > 0 && m.gate != nil {
			n := m.gate.TodayAccountCalls(ctx, m.accountID)
			if n >= m.dailyLimit {
				until := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
				return Response{}, WaitError{RetryAfter: until}
			}
		}
		if !m.broker.HasPresence(m.accountID) {
			return Response{}, WaitError{RetryAfter: time.Now().Add(5 * time.Second)}
		}
	}

	id, taken, answerCh, err := m.broker.Park(m.accountID, m.kind, m.provider, m.modelName, m.background, r)
	if err != nil {
		return Response{}, err
	}

	handOutWait := relayHandOutBackground
	answerWait := relayAnswerBackground
	if !m.background {
		handOutWait = relayHandOutUser
		answerWait = relayAnswerUser
	}

	start := time.Now()

	select {
	case <-taken:
	case <-time.After(handOutWait):
		m.broker.Cancel(id)
		if m.background {
			return Response{}, WaitError{RetryAfter: time.Now().Add(5 * time.Second)}
		}
		return Response{}, ErrNoBrowser
	case <-ctx.Done():
		m.broker.Cancel(id)
		return Response{}, ctx.Err()
	}

	var resp Response
	var outcome string
	var callErr error

	select {
	case ans := <-answerCh:
		dur := int(time.Since(start).Milliseconds())
		switch ans.FailClass {
		case "refused":
			callErr = ErrRelayRefused
			outcome = "refused"
		case "limit":
			callErr = WaitError{RetryAfter: time.Now().Add(paidBulkDelay)}
			outcome = "limit"
		case "failed":
			callErr = ErrRelayFailed
			outcome = "failed"
		default:
			resp = Response{Text: ans.Text, InTokens: ans.InTokens, OutTokens: ans.OutTokens}
			outcome = "ok"
		}
		acct := sql.NullInt64{Int64: m.accountID, Valid: true}
		if m.gate != nil {
			m.gate.journal(ctx, m.kind, m.provider, m.modelName, m.background,
				len(r.Prompt), ans.InTokens, len(ans.Text), ans.OutTokens,
				dur, outcome, m.vacancyID, acct)
		}
		return resp, callErr
	case <-time.After(answerWait):
		dur := int(time.Since(start).Milliseconds())
		acct := sql.NullInt64{Int64: m.accountID, Valid: true}
		if m.gate != nil {
			m.gate.journal(ctx, m.kind, m.provider, m.modelName, m.background,
				len(r.Prompt), 0, 0, 0, dur, "no answer", m.vacancyID, acct)
		}
		return Response{}, ErrBrowserNoAnswer
	case <-ctx.Done():
		return Response{}, ctx.Err()
	}
}
