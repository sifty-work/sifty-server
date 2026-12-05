package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/shortlistcheck"
)

func TestRelayHandsCallOnlyToItsAccount(t *testing.T) {
	base, d, addSignedIn := newRelayServer(t)
	admin := cookieOf(base)
	grace, _ := addSignedIn("grace")

	callAs(t, base, admin, "PATCH", "/api/account/models", map[string]any{
		"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini", "allowPaidBulk": true,
	})

	vacancy := insertFullVacancy(t, d, "https://jobs.example.com/relay-hands-1", "Backend Engineer", "Testco")
	seedFacts(t, d, vacancy, "2026-01-01T00:00:00Z")
	profRes, _ := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Tester","targetRoles":["Backend Engineer"]}')`, harnessID)
	profID, _ := profRes.LastInsertId()

	ts := time.Now().UTC().Format(time.RFC3339)
	aSubject := fmt.Sprintf("%d/%d", profID, vacancy)
	d.Exec(`INSERT INTO job (kind,subject,priority,state,attempts,not_before,progress,error,params,created,updated) VALUES (?,?,0,'queued',0,?,'{}','',NULL,?,?)`,
		shortlistcheck.Kind, aSubject, ts, ts, ts)

	graceDone := make(chan int, 1)
	graceKeySaved := time.Now().UTC().Format(time.RFC3339)
	go func() {
		_, status := callAs(t, base, grace, "GET", "/api/extension/model-calls?waitSecs=3&keySavedAt="+graceKeySaved, nil)
		graceDone <- status
	}()

	adminKeySaved := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339)
	text, status := callAs(t, base, admin, "GET", "/api/extension/model-calls?waitSecs=20&keySavedAt="+adminKeySaved, nil)
	if status != 200 {
		t.Fatalf("admin GET = %d %s, want 200", status, text)
	}
	var resp relayCallResp
	if err := json.Unmarshal([]byte(text), &resp); err != nil {
		t.Fatalf("unmarshal relay call: %v", err)
	}

	if _, s := callAs(t, base, grace, "POST", fmt.Sprintf("/api/extension/model-calls/%d", resp.ID), map[string]any{"text": "stolen"}); s != 404 {
		t.Errorf("grace delivers admin call: got %d, want 404", s)
	}

	select {
	case s := <-graceDone:
		if s != 204 {
			t.Errorf("grace GET = %d, want 204", s)
		}
	case <-time.After(10 * time.Second):
		t.Error("grace GET did not return")
	}

	if _, s := callAs(t, base, admin, "POST", fmt.Sprintf("/api/extension/model-calls/%d", resp.ID), map[string]any{"text": "result", "inTokens": 10, "outTokens": 5}); s != 204 {
		t.Errorf("admin delivers call: got %d, want 204", s)
	}
}

func TestRelayUsesAnswersModelForAnswersWork(t *testing.T) {
	base, d, _ := newRelayServer(t)
	admin := cookieOf(base)
	callAs(t, base, admin, "PATCH", "/api/account/models", map[string]any{
		"provider": "openai", "modelCheck": "gpt-check", "modelAnswers": "gpt-answers", "allowPaidBulk": true,
	})
	vacancy := insertFullVacancy(t, d, "https://jobs.example.com/relay-route-check", "Engineer", "Routeco")
	adminKeySaved := time.Now().UTC().Format(time.RFC3339)

	pasteDone := make(chan struct{})
	go func() {
		defer close(pasteDone)
		callAs(t, base, admin, "POST", fmt.Sprintf("/api/vacancies/%d/application/paste", vacancy), map[string]any{"text": "Tell me about your work experience and professional background"})
	}()

	text, status := callAs(t, base, admin, "GET", "/api/extension/model-calls?waitSecs=20&keySavedAt="+adminKeySaved, nil)
	if status != 200 {
		t.Fatalf("paste GET = %d %s, want 200", status, text)
	}
	var pasteResp relayCallResp
	if err := json.Unmarshal([]byte(text), &pasteResp); err != nil {
		t.Fatalf("unmarshal paste call: %v", err)
	}
	if pasteResp.Model != "gpt-answers" {
		t.Errorf("paste call model = %q, want gpt-answers (ModelAnswers)", pasteResp.Model)
	}
	callAs(t, base, admin, "POST", fmt.Sprintf("/api/extension/model-calls/%d", pasteResp.ID), map[string]any{"text": `{"questions":[]}`, "inTokens": 1, "outTokens": 1})
	select {
	case <-pasteDone:
	case <-time.After(10 * time.Second):
		t.Error("paste call did not complete")
	}

	seedFacts(t, d, vacancy, "2026-01-01T00:00:00Z")
	profRes, _ := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Tester","targetRoles":["Engineer"]}')`, harnessID)
	profID, _ := profRes.LastInsertId()
	ts := time.Now().UTC().Format(time.RFC3339)
	checkSubject := fmt.Sprintf("%d/%d", profID, vacancy)
	d.Exec(`INSERT INTO job (kind,subject,priority,state,attempts,not_before,progress,error,params,created,updated) VALUES (?,?,0,'queued',0,?,'{}','',NULL,?,?)`,
		shortlistcheck.Kind, checkSubject, ts, ts, ts)

	text, status = callAs(t, base, admin, "GET", "/api/extension/model-calls?waitSecs=20&keySavedAt="+adminKeySaved, nil)
	if status != 200 {
		t.Fatalf("check GET = %d %s, want 200", status, text)
	}
	var checkResp relayCallResp
	if err := json.Unmarshal([]byte(text), &checkResp); err != nil {
		t.Fatalf("unmarshal check call: %v", err)
	}
	if checkResp.Model != "gpt-check" {
		t.Errorf("shortlist_check call model = %q, want gpt-check (ModelCheck)", checkResp.Model)
	}
	callAs(t, base, admin, "POST", fmt.Sprintf("/api/extension/model-calls/%d", checkResp.ID), map[string]any{"text": `{"answers":[]}`, "inTokens": 1, "outTokens": 1})
}

func TestOneAccountsHeldCallsNeverStopAnother(t *testing.T) {
	t.Run("daily limit", func(t *testing.T) {
		base, d, addSignedIn := newRelayServer(t)
		admin := cookieOf(base)
		grace, graceID := addSignedIn("grace")

		callAs(t, base, admin, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini", "allowPaidBulk": true, "dailyLimit": 1,
		})
		callAs(t, base, grace, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini", "allowPaidBulk": true,
		})

		today := time.Now().UTC().Format(time.RFC3339)
		d.Exec(`INSERT INTO model_call (created_at,kind,background,provider,model,chars_in,tokens_in,chars_out,tokens_out,duration_ms,outcome,vacancy_id,account) VALUES (?,?,1,'openai','gpt-4o-mini',0,0,0,0,0,'ok',NULL,?)`,
			today, shortlistcheck.Kind, harnessID)

		vacancy := insertFullVacancy(t, d, "https://jobs.example.com/relay-limit-1", "Engineer", "Limitco")
		seedFacts(t, d, vacancy, "2026-01-01T00:00:00Z")

		profARes, _ := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"A","targetRoles":["Engineer"]}')`, harnessID)
		profAID, _ := profARes.LastInsertId()
		profBRes, _ := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"B","targetRoles":["Engineer"]}')`, graceID)
		profBID, _ := profBRes.LastInsertId()

		ts := time.Now().UTC().Format(time.RFC3339)
		aSubject := fmt.Sprintf("%d/%d", profAID, vacancy)
		bSubject := fmt.Sprintf("%d/%d", profBID, vacancy)
		d.Exec(`INSERT INTO job (kind,subject,priority,state,attempts,not_before,progress,error,params,created,updated) VALUES (?,?,0,'queued',0,?,'{}','',NULL,?,?)`,
			shortlistcheck.Kind, aSubject, ts, ts, ts)
		d.Exec(`INSERT INTO job (kind,subject,priority,state,attempts,not_before,progress,error,params,created,updated) VALUES (?,?,0,'queued',0,?,'{}','',NULL,?,?)`,
			shortlistcheck.Kind, bSubject, ts, ts, ts)

		graceKeySaved := time.Now().UTC().Format(time.RFC3339)
		text, status := callAs(t, base, grace, "GET", "/api/extension/model-calls?waitSecs=20&keySavedAt="+graceKeySaved, nil)
		if status != 200 {
			t.Fatalf("grace GET = %d %s, want 200 (B's call)", status, text)
		}

		var aState, aNotBefore string
		waitFor(t, 5*time.Second, func() bool {
			d.QueryRow(`SELECT state, not_before FROM job WHERE kind=? AND subject=?`, shortlistcheck.Kind, aSubject).Scan(&aState, &aNotBefore)
			return aState == "queued" && aNotBefore > time.Now().UTC().Format(time.RFC3339)
		})
		tomorrow := time.Now().UTC().Truncate(24 * time.Hour).Add(24 * time.Hour)
		nb, _ := time.Parse(time.RFC3339, aNotBefore)
		if aState != "queued" || nb.Before(tomorrow.Add(-time.Minute)) {
			t.Errorf("A's job state=%q not_before=%q, want queued at or after tomorrow", aState, aNotBefore)
		}

		var bResp relayCallResp
		json.Unmarshal([]byte(text), &bResp)
		callAs(t, base, grace, "POST", fmt.Sprintf("/api/extension/model-calls/%d", bResp.ID), map[string]any{"text": "result"})
	})

	t.Run("paid bulk off", func(t *testing.T) {
		base, d, addSignedIn := newRelayServer(t)
		admin := cookieOf(base)
		charlie, charlieID := addSignedIn("charlie")

		callAs(t, base, admin, "PATCH", "/api/models", map[string]any{"allowPaidBulk": true})
		callAs(t, base, charlie, "PATCH", "/api/account/models", map[string]any{
			"provider": "openai", "modelCheck": "gpt-4o-mini", "modelAnswers": "gpt-4o-mini", "allowPaidBulk": false,
		})

		vacancy := insertFullVacancy(t, d, "https://jobs.example.com/relay-bulk-1", "Engineer", "Bulkco")
		seedFacts(t, d, vacancy, "2026-01-01T00:00:00Z")
		profCRes, _ := d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"C","targetRoles":["Engineer"]}')`, charlieID)
		profCID, _ := profCRes.LastInsertId()

		ts := time.Now().UTC().Format(time.RFC3339)
		cSubject := fmt.Sprintf("%d/%d", profCID, vacancy)
		d.Exec(`INSERT INTO job (kind,subject,priority,state,attempts,not_before,progress,error,params,created,updated) VALUES (?,?,0,'queued',0,?,'{}','',NULL,?,?)`,
			shortlistcheck.Kind, cSubject, ts, ts, ts)

		charlieKeySaved := time.Now().UTC().Format(time.RFC3339)
		_, status := callAs(t, base, charlie, "GET", "/api/extension/model-calls?waitSecs=3&keySavedAt="+charlieKeySaved, nil)
		if status != 204 {
			t.Errorf("charlie GET = %d, want 204 (bulk off prevents relay)", status)
		}

		var cState, cErr string
		waitFor(t, 5*time.Second, func() bool {
			d.QueryRow(`SELECT state, error FROM job WHERE kind=? AND subject=?`, shortlistcheck.Kind, cSubject).Scan(&cState, &cErr)
			return cState != "" && cState != "queued" && cState != "running"
		})
		if !strings.Contains(cErr, "bulk") {
			t.Errorf("C's job ended %q %q, want paid-bulk refusal", cState, cErr)
		}
	})
}
