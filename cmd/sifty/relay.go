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

type relayBroker struct {
	mu                sync.Mutex
	byID              map[int64]*pendingCall
	byAccount         map[int64][]*pendingCall
	notify            map[int64]chan struct{}
	presenceByAccount map[int64]time.Time
	nextID            atomic.Int64
	now               func() time.Time
}

func newRelayBroker(now func() time.Time) *relayBroker {
	return &relayBroker{
		byID:              make(map[int64]*pendingCall),
		byAccount:         make(map[int64][]*pendingCall),
		notify:            make(map[int64]chan struct{}),
		presenceByAccount: make(map[int64]time.Time),
		now:               now,
	}
}

func (b *relayBroker) HasPresence(accountID int64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	t, ok := b.presenceByAccount[accountID]
	if !ok {
		return false
	}
	return b.now().Sub(t) < models.PresenceWindow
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

func (b *relayBroker) updatePresence(accountID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.presenceByAccount[accountID] = b.now()
}

func (b *relayBroker) takePending(accountID int64, nonBgOnly bool) *pendingCall {
	b.mu.Lock()
	defer b.mu.Unlock()
	list := b.byAccount[accountID]
	if !nonBgOnly && len(list) > 0 {
		pc := list[0]
		b.byAccount[accountID] = list[1:]
		return pc
	}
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

type relayKeyInfoResp struct {
	Provider   string     `json:"provider,omitempty"`
	KeyState   string     `json:"keyState,omitempty"`
	KeySavedAt *time.Time `json:"keySavedAt,omitempty"`
}

func registerRelayRoutes(mux *http.ServeMux, logger *slog.Logger, broker *relayBroker, gate *models.Gate) {
	server.Handle(mux, "GET /api/extension/key-info", logger, func(r *http.Request, _ struct{}) (relayKeyInfoResp, error) {
		accountID := server.Account(r.Context())
		return relayKeyInfoResp{
			Provider:   gate.AccountProvider(r.Context(), accountID),
			KeyState:   gate.AccountKeyState(accountID),
			KeySavedAt: gate.AccountKeySavedAt(accountID),
		}, nil
	})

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
		broker.updatePresence(accountID)
		gate.UpdateAccountPresence(accountID, keySavedAtPtr)

		if gate.AccountHeld(accountID) {
			if pc := broker.takePending(accountID, true); pc != nil {
				close(pc.takenCh)
				writeRelayCallResp(w, pc)
				return
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}

		notify := broker.subscribeNotify(accountID)
		defer broker.unsubscribeNotify(accountID)

		if pc := broker.takePending(accountID, false); pc != nil {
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

		if pc := broker.takePending(accountID, false); pc != nil {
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

		switch req.FailClass {
		case "", "refused", "limit", "failed":
		default:
			return struct{}{}, apperr.Invalid{Message: "unknown failClass"}
		}

		ans := models.RelayAnswer{
			Text:      req.Text,
			InTokens:  req.InTokens,
			OutTokens: req.OutTokens,
			FailClass: req.FailClass,
		}

		if req.FailClass != "" {
			gate.UpdateAccountOutcome(accountID, req.FailClass)
		} else {
			gate.UpdateAccountOutcome(accountID, "ok")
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
