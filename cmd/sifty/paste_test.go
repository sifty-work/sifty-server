package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/sifty-works/sifty-server/internal/models"
)

type extracting struct{ calls atomic.Int32 }

func (m *extracting) Complete(_ context.Context, r models.Request) (models.Response, error) {
	if strings.Contains(r.Prompt, "\nPASTED FORM\n") {
		m.calls.Add(1)
		return models.Response{Text: `{"questions":[{"label":"Tell us about a project","required":true,"options":[]}]}`}, nil
	}
	return models.Response{Text: `{"answers":[]}`}, nil
}

func (f formFix) paste(t *testing.T, text string) []map[string]any {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"text": text})
	resp, err := http.Post(f.base+fmt.Sprintf("/api/vacancies/%d/application/paste", f.vacancy), "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []map[string]any
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&out) != nil {
		t.Fatalf("paste: status %d", resp.StatusCode)
	}
	return out
}

func TestPastedFormCallsTheModelOnlyWhenCodeFindsNoQuestion(t *testing.T) {
	m := &extracting{}
	f := newFormFixWith(t, ashbyPage, "https://jobs.ashbyhq.com/api/non-user-graphql", m)

	if found := f.paste(t, "Apply\nWhy do you want to join? *\nBecause\nOption A\nOption B\nSubmit application"); len(found) != 1 || len(found[0]["options"].([]any)) != 3 {
		t.Fatalf("questions found by code: %v", found)
	}
	if n := m.calls.Load(); n != 0 {
		t.Fatalf("model calls when code found a question = %d, want 0", n)
	}

	if found := f.paste(t, "We are looking for someone who loves payments."); len(found) != 1 || found[0]["label"] != "Tell us about a project" {
		t.Fatalf("questions found by the model: %v", found)
	}
	if n := m.calls.Load(); n != 1 {
		t.Fatalf("model calls when code found no question = %d, want 1", n)
	}
}
