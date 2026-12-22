package candidate_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/catalog"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/inbox"
	"github.com/sifty-works/sifty-server/internal/server"
)

type testOwners struct{ d *db.DB }

func (o testOwners) VacancyTitles(ctx context.Context, ids []int64) (map[int64]string, error) {
	return catalog.VacancyTitles(ctx, o.d, ids)
}

func (o testOwners) CurrentVacancy(ctx context.Context, id int64) (int64, error) {
	return catalog.CurrentVacancyID(ctx, o.d, id)
}

func (testOwners) DeleteProfileExclusions(ctx context.Context, x candidate.Execer, account, profile int64) error {
	return inbox.DeleteProfileExclusions(ctx, x, account, profile)
}

func openTestDB(t *testing.T) *db.DB {
	t.Helper()
	d, err := db.Open(filepath.Join(t.TempDir(), "test.db"), db.Migrations)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err := d.Exec(`INSERT INTO account (id, login, password, created_at) VALUES (1, 'ada', 'x', '2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("add account: %v", err)
	}
	if _, err := d.Exec(`INSERT INTO profile (account, data) VALUES (1, '{"name":"Default"}')`); err != nil {
		t.Fatalf("add a profile: %v", err)
	}
	return d
}

func newServer(t *testing.T, d *db.DB, changed ...func()) *httptest.Server {
	return newServerWithFiles(t, d, "", changed...)
}

func newServerWithFiles(t *testing.T, d *db.DB, filesDir string, changed ...func()) *httptest.Server {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := server.New(server.Options{
		Version:           "test",
		Port:              9999,
		Logger:            logger,
		BinaryUploadPaths: []string{"/api/me/photo"},
		Session:           func(*http.Request) (server.Who, error) { return server.Who{Account: 1, Admin: true}, nil },
	}, func(mux *http.ServeMux) {
		var notify func()
		if len(changed) > 0 {
			notify = changed[0]
		}
		candidate.RegisterRoutes(mux, d, filesDir, candidate.Readers{}, testOwners{d}, logger, notify, nil, func(string) bool { return false }, nil)
	})
	ts := httptest.NewServer(h)
	t.Cleanup(ts.Close)
	return ts
}

func get(t *testing.T, ts *httptest.Server, path string) (map[string]any, int) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
	req.Host = "127.0.0.1:9999"
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	defer resp.Body.Close()
	var body map[string]any
	json.NewDecoder(resp.Body).Decode(&body)
	return body, resp.StatusCode
}

func send(t *testing.T, ts *httptest.Server, method, path string, payload any) (map[string]any, int) {
	t.Helper()
	b, _ := json.Marshal(payload)
	req, _ := http.NewRequest(method, ts.URL+path, bytes.NewReader(b))
	req.Host = "127.0.0.1:9999"
	req.Header.Set("Content-Type", "application/json")
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return out, resp.StatusCode
}

func TestMeExperienceSectionRoundTrip(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d)

	out, status := send(t, ts, http.MethodPatch, "/api/me", map[string]any{
		"experience": []any{
			map[string]any{
				"company": "Acme Corp",
				"title":   "Senior Engineer",
				"current": true,
			},
		},
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH /api/me experience: status %d", status)
	}
	exp, _ := out["experience"].([]any)
	if len(exp) != 1 {
		t.Fatalf("experience: got %d, want 1", len(exp))
	}
}

func TestSavingMyDataOrAProfileReportsAChange(t *testing.T) {
	calls := 0
	ts := newServer(t, openTestDB(t), func() { calls++ })
	get(t, ts, "/api/profiles/1")
	for i, req := range []struct{ method, path string }{
		{http.MethodPatch, "/api/me"}, {http.MethodPost, "/api/profiles"}, {http.MethodPatch, "/api/profiles/1"},
	} {
		if _, status := send(t, ts, req.method, req.path, map[string]any{"name": "Remote Work"}); status != http.StatusOK {
			t.Fatalf("%s %s: status %d", req.method, req.path, status)
		}
		if calls != i+1 {
			t.Errorf("after %s %s: %d changes reported, want %d", req.method, req.path, calls, i+1)
		}
	}
}

func TestDeleteFirstProfileIsRejected(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d)

	_, status := send(t, ts, http.MethodDelete, "/api/profiles/1", struct{}{})
	if status != http.StatusUnprocessableEntity {
		t.Errorf("delete first profile: status %d, want 422", status)
	}
}

func TestActiveProfileUsedWhenListHasNoProfileParam(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d)

	send(t, ts, http.MethodPost, "/api/profiles", map[string]any{"name": "Second"})

	send(t, ts, http.MethodPut, "/api/active-profile", map[string]any{"id": 1})

	listOut, _ := get(t, ts, "/api/profiles")
	profiles, _ := listOut["profiles"].([]any)
	for _, p := range profiles {
		pm := p.(map[string]any)
		id := int64(pm["id"].(float64))
		active, _ := pm["active"].(bool)
		if id == 1 && !active {
			t.Error("profile 1 should be marked active in list")
		}
	}
}

func TestInheritanceEmptyFieldFilledFromFirstProfile(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d)

	send(t, ts, http.MethodPatch, "/api/profiles/1", map[string]any{
		"compensation": map[string]any{
			"cashMin":  60000.0,
			"currency": "EUR",
			"period":   "year",
			"grossNet": "gross",
		},
	})

	out, _ := send(t, ts, http.MethodPost, "/api/profiles", map[string]any{"name": "Second"})
	secondID := int64(out["id"].(float64))

	detail, status := get(t, ts, fmt.Sprintf("/api/profiles/%d", secondID))
	if status != http.StatusOK {
		t.Fatalf("GET profile detail: status %d", status)
	}

	inherited, _ := detail["inherited"].(map[string]any)
	if inherited == nil {
		t.Fatal("second profile should have an inherited map")
	}
	if _, ok := inherited["compensation"]; !ok {
		t.Error("compensation should be listed as inherited")
	}

	effective, _ := detail["effective"].(map[string]any)
	if effective["compensation"] == nil {
		t.Error("effective compensation should be non-nil (inherited from first)")
	}

	own, _ := detail["own"].(map[string]any)
	if own["compensation"] != nil {
		t.Error("own compensation should be nil — not stored on second profile")
	}
}

func TestInheritancePatchingInheritedValueUnchangedKeepsItInherited(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d)

	send(t, ts, http.MethodPatch, "/api/profiles/1", map[string]any{
		"compensation": map[string]any{"cashMin": 1000, "currency": "EUR", "period": "month"},
	})

	out, _ := send(t, ts, http.MethodPost, "/api/profiles", map[string]any{"name": "Second"})
	secondID := int64(out["id"].(float64))

	detail, _ := get(t, ts, fmt.Sprintf("/api/profiles/%d", secondID))
	effective, _ := detail["effective"].(map[string]any)
	effectiveComp := effective["compensation"]

	patched, status := send(t, ts, http.MethodPatch, fmt.Sprintf("/api/profiles/%d", secondID), map[string]any{
		"compensation": effectiveComp,
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH with inherited value: status %d", status)
	}
	inherited, _ := patched["inherited"].(map[string]any)
	if _, ok := inherited["compensation"]; !ok {
		t.Error("compensation must still be inherited after patching with the same value")
	}
	ownData, _ := patched["own"].(map[string]any)
	if ownData["compensation"] != nil {
		t.Error("own compensation must remain nil when patched with the inherited value")
	}

	patched2, status := send(t, ts, http.MethodPatch, fmt.Sprintf("/api/profiles/%d", secondID), map[string]any{
		"compensation": map[string]any{"cashMin": 2000, "currency": "USD", "period": "month"},
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH with different value: status %d", status)
	}
	inherited2, _ := patched2["inherited"].(map[string]any)
	if _, ok := inherited2["compensation"]; ok {
		t.Error("compensation must not be inherited after storing a different own value")
	}
}

func TestPatchAllNullCompensationOnNonFirstProfileIsInherited(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d)

	_, code := send(t, ts, http.MethodPatch, "/api/profiles/1", map[string]any{
		"compensation": map[string]any{
			"cashMin": 50000, "cashTarget": 70000,
			"currency": "USD", "period": "year",
		},
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH profile 1 compensation: status %d", code)
	}

	body, code := send(t, ts, http.MethodPost, "/api/profiles", map[string]any{"name": "Alt"})
	if code != http.StatusOK {
		t.Fatalf("POST profiles: status %d", code)
	}
	id2 := int64(body["id"].(float64))

	_, code = send(t, ts, http.MethodPatch, fmt.Sprintf("/api/profiles/%d", id2), map[string]any{
		"compensation": map[string]any{
			"cashMin": nil, "cashTarget": nil, "equityOnTop": nil,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("PATCH profile 2 all-null compensation: status %d", code)
	}

	got, code := get(t, ts, fmt.Sprintf("/api/profiles/%d", id2))
	if code != http.StatusOK {
		t.Fatalf("GET profile 2: status %d", code)
	}
	inheritedRaw, hasInherited := got["inherited"]
	if !hasInherited || inheritedRaw == nil {
		t.Fatal("profile 2 inherited: nil — empty compensation should have been removed and compensation stays inherited")
	}
	inherited, ok := inheritedRaw.(map[string]any)
	if !ok {
		t.Fatalf("profile 2 inherited: unexpected type %T", inheritedRaw)
	}
	if _, ok := inherited["compensation"]; !ok {
		t.Errorf("profile 2 compensation should be inherited after all-null patch; inherited=%v", inherited)
	}
	own, _ := got["own"].(map[string]any)
	if own["compensation"] != nil {
		t.Errorf("own compensation should be absent after all-null patch, got %v", own["compensation"])
	}
}

func TestQARoundTrip(t *testing.T) {
	d := openTestDB(t)
	ts := newServer(t, d)

	listOut, status := get(t, ts, "/api/qa")
	if status != http.StatusOK {
		t.Fatalf("GET /api/qa: status %d", status)
	}
	items, _ := listOut["items"].([]any)
	if len(items) != 0 {
		t.Fatalf("initial Q&A list: got %d items, want 0", len(items))
	}

	created, status := send(t, ts, http.MethodPost, "/api/qa", map[string]any{
		"question": "Tell me about yourself.",
	})
	if status != http.StatusOK {
		t.Fatalf("POST /api/qa: status %d, body: %v", status, created)
	}
	if created["question"] != "Tell me about yourself." {
		t.Errorf("created question = %v", created["question"])
	}
	if created["answer"] != "" {
		t.Errorf("created answer without body field: got %v, want empty", created["answer"])
	}
	id := int64(created["id"].(float64))

	withAnswer, status := send(t, ts, http.MethodPost, "/api/qa", map[string]any{
		"question": "What is your notice period?",
		"answer":   "Two weeks.",
	})
	if status != http.StatusOK {
		t.Fatalf("POST /api/qa with answer: status %d, body: %v", status, withAnswer)
	}
	if withAnswer["answer"] != "Two weeks." {
		t.Errorf("created answer = %v, want %q", withAnswer["answer"], "Two weeks.")
	}
	withAnswerID := int64(withAnswer["id"].(float64))
	send(t, ts, http.MethodDelete, "/api/qa", map[string]any{"id": withAnswerID})

	updated, status := send(t, ts, http.MethodPatch, "/api/qa", map[string]any{
		"id":     id,
		"answer": "I am a software engineer.",
	})
	if status != http.StatusOK {
		t.Fatalf("PATCH /api/qa: status %d, body: %v", status, updated)
	}
	if updated["answer"] != "I am a software engineer." {
		t.Errorf("updated answer = %v", updated["answer"])
	}

	listOut, _ = get(t, ts, "/api/qa")
	items, _ = listOut["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("after create: %d items, want 1", len(items))
	}
	item := items[0].(map[string]any)
	if item["answer"] != "I am a software engineer." {
		t.Errorf("listed answer = %v", item["answer"])
	}

	_, status = send(t, ts, http.MethodDelete, "/api/qa", map[string]any{"id": id})
	if status != http.StatusNoContent {
		t.Errorf("DELETE /api/qa: status %d, want 204", status)
	}

	listOut, _ = get(t, ts, "/api/qa")
	items, _ = listOut["items"].([]any)
	if len(items) != 0 {
		t.Errorf("after delete: %d items, want 0", len(items))
	}
}
