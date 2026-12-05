package main

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/models"
	"github.com/sifty-works/sifty-server/internal/server"
)

const (
	presenceWindow = time.Minute
	limitHold      = 10 * time.Minute
)

type relayOutcome struct {
	class string
	at    time.Time
}

type pendingCall struct {
	id         int64
	accountID  int64
	kind       string
	provider   string
	modelName  string
	background bool
	request    models.Request
	takenCh    chan struct{}
	answerCh   chan models.RelayAnswer
}

type relayKeyState struct {
	keySavedAt *time.Time
	lastSeen   time.Time
	outcome    *relayOutcome
	limitUntil *time.Time
}

type relayBroker struct {
	mu        sync.Mutex
	byID      map[int64]*pendingCall
	byAccount map[int64][]*pendingCall
	notify    map[int64]chan struct{}
	keyStates map[int64]*relayKeyState
	nextID    atomic.Int64
	now       func() time.Time
}

func newRelayBroker(now func() time.Time) *relayBroker {
	return &relayBroker{
		byID:      make(map[int64]*pendingCall),
		byAccount: make(map[int64][]*pendingCall),
		notify:    make(map[int64]chan struct{}),
		keyStates: make(map[int64]*relayKeyState),
		now:       now,
	}
}

func (b *relayBroker) HasPresence(accountID int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	ks, ok := b.keyStates[accountID]
	if !ok {
		return false
	}
	return b.now().Sub(ks.lastSeen) < presenceWindow
}

func (b *relayBroker) Park(accountID int64, kind, provider, modelName string, background bool, r models.Request) (int64, <-chan struct{}, <-chan models.RelayAnswer, error) {
	id := b.nextID.Add(1)
	pc := &pendingCall{
		id:         id,
		accountID:  accountID,
		kind:       kind,
		provider:   provider,
		modelName:  modelName,
		background: background,
		request:    r,
		takenCh:    make(chan struct{}),
		answerCh:   make(chan models.RelayAnswer, 1),
	}
	b.mu.Lock()
	b.byID[id] = pc
	b.byAccount[accountID] = append(b.byAccount[accountID], pc)
	notify := b.notify[accountID]
	b.mu.Unlock()
	if notify != nil {
		select {
		case notify <- struct{}{}:
		default:
		}
	}
	return id, pc.takenCh, pc.answerCh, nil
}

func (b *relayBroker) Cancel(id int64) {
	b.mu.Lock()
	pc, ok := b.byID[id]
	if ok {
		delete(b.byID, id)
		list := b.byAccount[pc.accountID]
		for i, p := range list {
			if p.id == id {
				b.byAccount[pc.accountID] = append(list[:i], list[i+1:]...)
				break
			}
		}
	}
	b.mu.Unlock()
}

func (b *relayBroker) updatePresence(accountID int64, keySavedAt *time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ks, ok := b.keyStates[accountID]
	if !ok {
		ks = &relayKeyState{}
		b.keyStates[accountID] = ks
	}
	ks.lastSeen = b.now()
	if keySavedAt != nil && (ks.keySavedAt == nil || keySavedAt.After(*ks.keySavedAt)) {
		ks.keySavedAt = keySavedAt
		if ks.outcome != nil && ks.outcome.class == "refused" && keySavedAt.After(ks.outcome.at) {
			ks.outcome = nil
		}
	}
}

func (b *relayBroker) recordOutcome(accountID int64, class string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	ks, ok := b.keyStates[accountID]
	if !ok {
		ks = &relayKeyState{}
		b.keyStates[accountID] = ks
	}
	ks.outcome = &relayOutcome{class: class, at: b.now()}
	if class == "limit" {
		until := b.now().Add(limitHold)
		ks.limitUntil = &until
	} else {
		ks.limitUntil = nil
	}
}

func (b *relayBroker) isHeld(accountID int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	ks, ok := b.keyStates[accountID]
	if !ok {
		return false
	}
	if ks.outcome != nil && ks.outcome.class == "refused" {
		if ks.keySavedAt == nil || !ks.keySavedAt.After(ks.outcome.at) {
			return true
		}
	}
	if ks.limitUntil != nil && b.now().Before(*ks.limitUntil) {
		return true
	}
	return false
}

func (b *relayBroker) KeyState(accountID int64) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	ks, ok := b.keyStates[accountID]
	if !ok {
		return "No key"
	}
	if ks.keySavedAt == nil {
		return "No key"
	}
	if b.now().Sub(ks.lastSeen) >= presenceWindow {
		return "Not connected"
	}
	if ks.outcome == nil {
		return "Working"
	}
	switch ks.outcome.class {
	case "refused":
		if ks.keySavedAt != nil && ks.keySavedAt.After(ks.outcome.at) {
			return "Working"
		}
		return "Refused"
	case "limit":
		if ks.limitUntil != nil && b.now().Before(*ks.limitUntil) {
			return "Waiting"
		}
		return "Working"
	}
	return "Working"
}

func (b *relayBroker) KeySavedAt(accountID int64) *time.Time {
	b.mu.Lock()
	defer b.mu.Unlock()
	ks, ok := b.keyStates[accountID]
	if !ok {
		return nil
	}
	return ks.keySavedAt
}

func (b *relayBroker) takePending(accountID int64) *pendingCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.byAccount[accountID]
	if len(list) == 0 {
		return nil
	}
	pc := list[0]
	b.byAccount[accountID] = list[1:]
	return pc
}

func (b *relayBroker) takePendingNonBackground(accountID int64) *pendingCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.byAccount[accountID]
	for i, pc := range list {
		if !pc.background {
			b.byAccount[accountID] = append(list[:i], list[i+1:]...)
			return pc
		}
	}
	return nil
}

func (b *relayBroker) subscribeNotify(accountID int64) chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan struct{}, 1)
	b.notify[accountID] = ch
	return ch
}

func (b *relayBroker) unsubscribeNotify(accountID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	delete(b.notify, accountID)
}

func (b *relayBroker) deliver(id int64, sessionAccountID int64, ans models.RelayAnswer) bool {
	b.mu.Lock()
	pc, ok := b.byID[id]
	if ok {
		if pc.accountID != sessionAccountID {
			b.mu.Unlock()
			return false
		}
		delete(b.byID, id)
	}
	b.mu.Unlock()
	if !ok {
		return false
	}
	pc.answerCh <- ans
	return true
}

type relayCallResp struct {
	ID          int64           `json:"id"`
	Kind        string          `json:"kind"`
	Provider    string          `json:"provider"`
	Model       string          `json:"model"`
	Prompt      string          `json:"prompt"`
	Schema      json.RawMessage `json:"schema,omitempty"`
	Temperature *float64        `json:"temperature,omitempty"`
	Background  bool            `json:"background"`
}

type relayPostReq struct {
	Text      string `json:"text"`
	InTokens  int    `json:"inTokens"`
	OutTokens int    `json:"outTokens"`
	FailClass string `json:"failClass"`
}

func registerRelayRoutes(mux *http.ServeMux, logger *slog.Logger, broker *relayBroker) {
	server.HandleRaw(mux, "GET /api/extension/model-calls", relayCallResp{}, func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		accountID := server.Account(ctx)

		waitSecs := 20
		if s := r.URL.Query().Get("waitSecs"); s != "" {
			if n, err := strconv.Atoi(s); err == nil && n > 0 {
				waitSecs = n
			}
		}

		keySavedAtStr := r.URL.Query().Get("keySavedAt")
		if keySavedAtStr == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		var keySavedAtPtr *time.Time
		if t, err := time.Parse(time.RFC3339, keySavedAtStr); err == nil {
			keySavedAtPtr = &t
		}
		broker.updatePresence(accountID, keySavedAtPtr)

		if broker.isHeld(accountID) {
			if pc := broker.takePendingNonBackground(accountID); pc != nil {
				close(pc.takenCh)
				writeRelayCallResp(w, pc)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		notify := broker.subscribeNotify(accountID)
		defer broker.unsubscribeNotify(accountID)

		if pc := broker.takePending(accountID); pc != nil {
			close(pc.takenCh)
			writeRelayCallResp(w, pc)
			return
		}

		select {
		case <-notify:
		case <-time.After(time.Duration(waitSecs) * time.Second):
			w.WriteHeader(http.StatusNoContent)
			return
		case <-ctx.Done():
			return
		}

		if pc := broker.takePending(accountID); pc != nil {
			close(pc.takenCh)
			writeRelayCallResp(w, pc)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	server.Handle(mux, "POST /api/extension/model-calls/{id}", logger, func(r *http.Request, req relayPostReq) (struct{}, error) {
		accountID := server.Account(r.Context())
		idStr := r.PathValue("id")
		id, err := strconv.ParseInt(idStr, 10, 64)
		if err != nil {
			return struct{}{}, apperr.NotFound{Message: "model call not found"}
		}

		broker.mu.Lock()
		pc, ok := broker.byID[id]
		broker.mu.Unlock()

		if !ok || pc.accountID != accountID {
			return struct{}{}, apperr.NotFound{Message: "model call not found"}
		}

		ans := models.RelayAnswer{
			Text:      req.Text,
			InTokens:  req.InTokens,
			OutTokens: req.OutTokens,
			FailClass: req.FailClass,
		}

		if req.FailClass != "" {
			broker.recordOutcome(accountID, req.FailClass)
		} else {
			broker.recordOutcome(accountID, "ok")
		}

		if !broker.deliver(id, accountID, ans) {
			return struct{}{}, apperr.NotFound{Message: "model call not found"}
		}
		return struct{}{}, nil
	})
}

func writeRelayCallResp(w http.ResponseWriter, pc *pendingCall) {
	resp := relayCallResp{
		ID:          pc.id,
		Kind:        pc.kind,
		Provider:    pc.provider,
		Model:       pc.modelName,
		Prompt:      pc.request.Prompt,
		Schema:      pc.request.Schema,
		Temperature: pc.request.Temperature,
		Background:  pc.background,
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	json.NewEncoder(w).Encode(resp)
}
