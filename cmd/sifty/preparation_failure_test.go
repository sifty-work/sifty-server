package main

import (
	"context"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sifty-works/sifty-server/internal/config"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/models"
)

func TestAPreparationRefusesUntilTheAccountHasAKey(t *testing.T) {
	f := newFormFixOn(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", func(d *db.DB, store *config.Store) modelSource {
		return models.NewGate(d, store, false, nil, nil)
	}, filepath.Join(t.TempDir(), "sifty.yaml"))
	f.site.answer(200, ashbyForm)
	f.shortlist(t)
	view := f.settled(t)

	text, _ := view["text"].(string)
	const refusal = "Add your key in the Sifty extension (Settings › Models)."
	if view["state"] != "failed" || text != refusal || view["action"] != "Retry preparation" {
		t.Errorf("view = %v %q %v, want a failed preparation with the key refusal and Retry preparation", view["state"], text, view["action"])
	}
}

type failingAfter struct {
	inner models.Model
	fail  atomic.Bool
}

func (m *failingAfter) Complete(ctx context.Context, r models.Request) (models.Response, error) {
	if m.fail.Load() {
		return models.Response{}, models.ErrNoProvider
	}
	return m.inner.Complete(ctx, r)
}

func TestAFailedRecheckKeepsThePreparedAnswers(t *testing.T) {
	m := &failingAfter{inner: &drafting{team: "Platform"}}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.site.answer(200, ashbyForm)
	f.shortlist(t)
	if view := f.settled(t); view["state"] != "ready" {
		t.Fatalf("first preparation = %v, want ready", view)
	}
	story := f.field(t, "story")
	if vals, _ := story["values"].([]any); len(vals) != 1 {
		t.Fatalf("story = %v, want a drafted answer", story)
	}

	m.fail.Store(true)
	f.site.answer(200, strings.TrimSuffix(ashbyForm, "\n]}]}}}}")+extraQuestionEntry)
	f.aged(t)
	f.application(t)
	view := f.settled(t)

	text, _ := view["text"].(string)
	if view["state"] != "unchecked" || !strings.HasPrefix(text, "Could not check the form for changes: No model is chosen") || view["action"] != "Retry preparation" {
		t.Errorf("view = %v %q %v, want the prepared form kept with a re-check problem that says why and Retry preparation", view["state"], text, view["action"])
	}
	if vals, _ := f.field(t, "story")["values"].([]any); len(vals) != 1 {
		t.Errorf("story after a failed re-check = %v, want the prepared answer kept", f.field(t, "story"))
	}
}

func TestAReCheckThatCannotReachTheSiteOfflineSaysWhy(t *testing.T) {
	m := &failingAfter{inner: &drafting{team: "Platform"}}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)
	f.site.answer(200, ashbyForm)
	f.shortlist(t)
	if view := f.settled(t); view["state"] != "ready" {
		t.Fatalf("first preparation = %v, want ready", view)
	}
	f.site.mu.Lock()
	f.site.err = fetch.ErrOffline
	f.site.mu.Unlock()
	f.aged(t)
	f.application(t)
	view := f.settled(t)
	text, _ := view["text"].(string)
	if view["state"] != "unchecked" || text != "Could not check the form for changes: This server runs offline (offline mode), so it cannot open the employer's page." {
		t.Errorf("view = %v %q, want the prepared form kept with the offline reason", view["state"], text)
	}
}
