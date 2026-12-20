package models

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/sifty-works/sifty-server/internal/apperr"
	"github.com/sifty-works/sifty-server/internal/config"
)

type checkResp struct {
	State string `json:"state"`
}

type modelsPatch struct {
	Work           map[string]string `json:"work,omitempty"`
	AllowPaidBulk  *bool             `json:"allowPaidBulk,omitempty"`
	Paused         *bool             `json:"paused,omitempty"`
	DailyLimit     *int              `json:"dailyLimit,omitempty"`
	PreciseReading *bool             `json:"preciseReading,omitempty"`
}

type providerView struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Model string `json:"model"`
	Cost  string `json:"cost"`
	State string `json:"state"`
}

type workView struct {
	Kind     string   `json:"kind"`
	Provider string   `json:"provider"`
	Choices  []string `json:"choices"`
}

type modelsResp struct {
	Providers      []providerView `json:"providers"`
	Work           []workView     `json:"work"`
	AllowPaidBulk  bool           `json:"allowPaidBulk"`
	Paused         bool           `json:"paused"`
	DailyLimit     int            `json:"dailyLimit"`
	TodayCalls     int            `json:"todayCalls"`
	PreciseReading bool           `json:"preciseReading"`
}

func getModels(ctx context.Context, gate *Gate) modelsResp {
	out := modelsResp{Providers: []providerView{}, Work: []workView{}}
	if gate == nil {
		return out
	}
	cfg := gate.Store().Get()
	status := gate.Status()
	names := slices.Sorted(maps.Keys(cfg.Providers))
	if names == nil {
		names = []string{}
	}
	for _, name := range names {
		pc := cfg.Providers[name]
		out.Providers = append(out.Providers, providerView{
			Name: name, Kind: pc.Type, Model: pc.Model, Cost: pc.Cost,
			State: status.Providers[name].State,
		})
	}
	for _, kind := range config.WorkKinds {
		out.Work = append(out.Work, workView{Kind: kind, Provider: cfg.WorkProviderFor(kind), Choices: names})
	}
	out.AllowPaidBulk = cfg.AllowPaidBulk
	out.Paused = status.Paused
	out.DailyLimit = cfg.DailyModelLimit
	out.PreciseReading = cfg.PreciseReadingOn()
	out.TodayCalls = gate.TodayBackgroundCalls(ctx)
	return out
}

func patchModels(ctx context.Context, gate *Gate, req modelsPatch, changed func()) (modelsResp, error) {
	if gate == nil {
		return getModels(ctx, gate), nil
	}
	if req.DailyLimit != nil && *req.DailyLimit < 0 {
		return modelsResp{}, apperr.Invalid{Message: "The daily limit of background calls (models and web searches) is 0 or more; 0 means no limit."}
	}
	if req.Work != nil || req.AllowPaidBulk != nil || req.DailyLimit != nil || req.PreciseReading != nil {
		err := gate.Store().Update(func(c *config.Config) error {
			for kind, provider := range req.Work {
				if !c.SetWorkProvider(kind, provider) {
					return apperr.Invalid{Message: fmt.Sprintf("There is no kind of model work called %s. A kind of model work is one of %s.", kind, config.JoinOr(config.WorkKinds))}
				}
			}
			if req.AllowPaidBulk != nil {
				c.AllowPaidBulk = *req.AllowPaidBulk
			}
			if req.DailyLimit != nil {
				c.DailyModelLimit = *req.DailyLimit
			}
			if req.PreciseReading != nil {
				c.PreciseReading = req.PreciseReading
			}
			return nil
		})
		if err != nil {
			return modelsResp{}, err
		}
		if changed != nil && (req.Work != nil || req.PreciseReading != nil || req.AllowPaidBulk != nil) {
			changed()
		}
	}
	if req.Paused != nil {
		if err := gate.SetPaused(ctx, *req.Paused); err != nil {
			return modelsResp{}, err
		}
	}
	return getModels(ctx, gate), nil
}

func checkProvider(ctx context.Context, gate *Gate, name string) checkResp {
	if gate == nil {
		return checkResp{State: "Offline"}
	}
	state, _ := gate.Check(ctx, name)
	if state == "" {
		state = "Offline"
	}
	return checkResp{State: state}
}

func CheckProviderHandler(gate *Gate) func(*http.Request, struct{}) (checkResp, error) {
	return func(r *http.Request, _ struct{}) (checkResp, error) {
		return checkProvider(r.Context(), gate, r.PathValue("name")), nil
	}
}

func ModelsHandler(gate *Gate) func(*http.Request, struct{}) (modelsResp, error) {
	return func(r *http.Request, _ struct{}) (modelsResp, error) {
		return getModels(r.Context(), gate), nil
	}
}

func PatchModelsHandler(gate *Gate, changed func()) func(*http.Request, modelsPatch) (modelsResp, error) {
	return func(r *http.Request, req modelsPatch) (modelsResp, error) {
		return patchModels(r.Context(), gate, req, changed)
	}
}

type settingsFile struct {
	Text    string `json:"text"`
	Backups string `json:"backups"`
	Ignored string `json:"ignored,omitempty"`
}

type settingsFilePut struct {
	Text string `json:"text"`
}

func SettingsFileHandler(gate *Gate) func(*http.Request, struct{}) (settingsFile, error) {
	return func(*http.Request, struct{}) (settingsFile, error) {
		text, err := gate.Store().Text()
		return settingsFile{Text: text, Backups: gate.Store().BackupsDir()}, err
	}
}

func PutSettingsFileHandler(gate *Gate, changed func()) func(*http.Request, settingsFilePut) (settingsFile, error) {
	return func(_ *http.Request, req settingsFilePut) (settingsFile, error) {
		store := gate.Store()
		before := store.Get().Providers
		unknown, err := store.Replace(req.Text)
		if err != nil {
			return settingsFile{}, err
		}
		gate.forgetChanged(before, store.Get().Providers)
		if changed != nil {
			changed()
		}
		return settingsFile{Text: req.Text, Backups: store.BackupsDir(), Ignored: config.IgnoredSentence(unknown)}, nil
	}
}

const (
	relayLongPoll   = 20
	relayPollSlice  = 2 * time.Second
	PageAnswerLimit = 8<<20 + 512<<10
)

type relayAnswerPost struct {
	Text      string `json:"text,omitempty"`
	InTokens  int    `json:"inTokens,omitempty"`
	OutTokens int    `json:"outTokens,omitempty"`
	Failure   string `json:"failure,omitempty"`

	Results []SearchHit `json:"results,omitempty"`

	Status      int    `json:"status,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	URL         string `json:"url,omitempty"`
	RetryAfter  string `json:"retryAfter,omitempty"`
	Body        string `json:"body,omitempty"`
}

func RelayTasksHandler(gate *Gate, account func(context.Context) int64, polled func(ctx context.Context, account int64, sites []string) func()) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		wait := relayLongPoll
		if n, err := strconv.Atoi(r.URL.Query().Get("wait")); err == nil && n > 0 && n < wait {
			wait = n
		}
		id, sites := account(r.Context()), r.URL.Query()["sites"]
		deadline := time.Now().Add(time.Duration(wait) * time.Second)
		var slice func()
		if polled != nil {
			slice = polled(r.Context(), id, sites)
		}
		var task RelayTask
		for {
			if slice != nil {
				slice()
			}
			left := max(time.Until(deadline), 0)
			var ok bool
			if task, ok = gate.Relay().Take(r.Context(), id, min(left, relayPollSlice), sites); ok {
				break
			}
			if left <= relayPollSlice || r.Context().Err() != nil {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(task)
	}
}

func RelayAnswerHandler(gate *Gate, account func(context.Context) int64, record, recordSearch func(ctx context.Context, account int64, failure string) error) func(*http.Request, relayAnswerPost) (struct{}, error) {
	return func(r *http.Request, p relayAnswerPost) (struct{}, error) {
		if p.Failure != "" && !slices.Contains([]string{FailRefused, FailLimit, FailFailed}, p.Failure) {
			return struct{}{}, apperr.Invalid{Message: "The failure must be refused, limit or failed."}
		}
		id := account(r.Context())
		answer := RelayAnswer{Text: p.Text, InTokens: p.InTokens, OutTokens: p.OutTokens, Failure: p.Failure, Results: p.Results,
			Status: p.Status, ContentType: p.ContentType, URL: p.URL, RetryAfter: p.RetryAfter, Body: []byte(p.Body)}
		taskType, ok := gate.Relay().Answer(id, r.PathValue("id"), answer)
		switch {
		case !ok:
			return struct{}{}, apperr.NotFound{Message: "That call is not waiting for an answer."}
		case taskType == TaskPage:
			return struct{}{}, nil
		case taskType == TaskSearch:
			return struct{}{}, recordSearch(r.Context(), id, p.Failure)
		}
		return struct{}{}, record(r.Context(), id, p.Failure)
	}
}
