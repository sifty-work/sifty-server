package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/auth"
	"github.com/sifty-works/sifty-server/internal/candidate"
	"github.com/sifty-works/sifty-server/internal/db"
	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/formread"
	"github.com/sifty-works/sifty-server/internal/runner"
)

const (
	jobPage  = "https://invaraxis.com/careers/platform-engineer"
	jobTitle = "Platform Engineer | Invaraxis"
)

type linkFix struct {
	d    *db.DB
	base string
	web  *fetchtest.Map
}

func newLinkFix(t *testing.T) linkFix {
	t.Helper()
	web := fetchtest.NewMap()
	f := newLinkFixOn(t, func(*db.DB) fetch.Fetcher { return web }, withOwnModel)
	f.web = web
	return f
}

func newLinkFixOn(t *testing.T, fetcher func(*db.DB) fetch.Fetcher, ownModel func(context.Context, int64) (bool, error)) linkFix {
	t.Helper()
	d := openTestDB(t)
	readers := candidate.Readers{PDF: candidate.ProgramText{Program: filepath.Join(t.TempDir(), "absent")}, Pages: fetcher(d)}
	accounts := addHarnessAccount(t, d)
	base := newRouteServerOwning(t, d, runner.New(d, nil, time.Now, nil), readers, nil, nil, accounts, nil, ownModel)
	u, _ := url.Parse(base)
	signInHarness(t, u.Host, accounts)
	return linkFix{d: d, base: base}
}

func (f linkFix) vacancy(t *testing.T, title string) int64 {
	t.Helper()
	return insertFullVacancy(t, f.d, fmt.Sprintf("https://board.example.test/%s/%d", title, time.Now().UnixNano()), title, "Invaraxis")
}

func (f linkFix) decide(t *testing.T, profile, vacancy int64, stage string) {
	t.Helper()
	if _, err := f.d.Exec(`INSERT INTO decision (profile, vacancy, stage, decided_at) VALUES (?, ?, ?, '2026-03-01T00:00:00Z')`, profile, vacancy, stage); err != nil {
		t.Fatal(err)
	}
}

func (f linkFix) second(t *testing.T) (who *http.Cookie, profile int64) {
	t.Helper()
	accounts := auth.New(f.d, time.Now)
	id, err := accounts.Add(context.Background(), "grace", harnessPassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.Exec(`INSERT INTO profile (account, data) VALUES (?, '{"name":"Default"}')`, id); err != nil {
		t.Fatal(err)
	}
	if err := f.d.QueryRow(`SELECT id FROM profile WHERE account=?`, id).Scan(&profile); err != nil {
		t.Fatal(err)
	}
	token, _, err := accounts.SignIn(context.Background(), "grace", harnessPassword, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	return &http.Cookie{Name: auth.SessionCookie, Value: token}, profile
}

func (f linkFix) send(t *testing.T, who *http.Cookie, method, path string, body any) (map[string]any, int) {
	t.Helper()
	if who == nil {
		return apiSend(t, method, f.base, path, body)
	}
	text, status := callAs(t, f.base, who, method, path, body)
	var out map[string]any
	json.Unmarshal([]byte(text), &out)
	return out, status
}

func (f linkFix) answerPage(address, title string) {
	f.web.Set(address, fetchtest.MapEntry{Response: fetch.Response{URL: address, Status: 200, ContentType: "text/html", Body: []byte("<html><head><title>" + title + "</title></head><body></body></html>")}})
}

type opened struct{ address, title, heading, text string }

func (f linkFix) press(t *testing.T, who *http.Cookie, p opened) map[string]any {
	t.Helper()
	out, status := f.send(t, who, http.MethodPost, "/api/extension/fill", map[string]any{"url": p.address, "title": p.title, "heading": p.heading, "text": p.text,
		"fields": []map[string]any{fillField("email", "Email", "email"), fillField("story", "Why Invaraxis?", "long_text")}})
	if status != http.StatusOK {
		t.Fatalf("press on %s: status %d: %v", p.address, status, out)
	}
	return out
}

func (f linkFix) employerPage(vacancy int64) (address string) {
	f.d.QueryRow(`SELECT COALESCE(MAX(url),'') FROM employer_page WHERE vacancy=?`, vacancy).Scan(&address)
	return address
}

func (f linkFix) formOf(account, vacancy int64) (address string) {
	f.d.QueryRow(`SELECT COALESCE(MAX(url),'') FROM application_form WHERE account=? AND vacancy=?`, account, vacancy).Scan(&address)
	return address
}

func (f linkFix) forms() (n int) {
	f.d.QueryRow(`SELECT count(*) FROM application_form`).Scan(&n)
	return n
}

func (f linkFix) jobs(kind string, account, vacancy int64) (n int) {
	f.d.QueryRow(`SELECT count(*) FROM job WHERE kind=? AND subject=?`, kind, runner.JobSubject(account, vacancy)).Scan(&n)
	return n
}

func (f linkFix) apply(t *testing.T, who *http.Cookie, vacancy, profile int64) map[string]any {
	t.Helper()
	view, status := f.send(t, who, http.MethodGet, fmt.Sprintf("/api/vacancies/%d?profile=%d", vacancy, profile), nil)
	if status != http.StatusOK {
		t.Fatalf("view: status %d", status)
	}
	actions, _ := view["actions"].([]any)
	for _, a := range actions {
		if m, _ := a.(map[string]any); m["key"] == "apply" {
			return m
		}
	}
	t.Fatalf("no apply action in %v", actions)
	return nil
}

func vacancyOf(reply map[string]any) float64 {
	v, _ := reply["vacancy"].(map[string]any)
	id, _ := v["id"].(float64)
	return id
}

func (f linkFix) view(t *testing.T, who *http.Cookie, vacancy int64) map[string]any {
	t.Helper()
	out, status := f.send(t, who, http.MethodGet, fmt.Sprintf("/api/vacancies/%d/application", vacancy), nil)
	if status != http.StatusOK {
		t.Fatalf("application view: status %d: %v", status, out)
	}
	return out
}

func TestTheExtensionLinksAPageToTheOneShortlistVacancyOfItsTitleAndCompany(t *testing.T) {
	t.Run("a page on the company's domain is linked, kept and seen by another account, and a second press matches by address", func(t *testing.T) {
		f := newLinkFix(t)
		myData(t, f.base)
		v := f.vacancy(t, "Platform Engineer")
		f.decide(t, 1, v, "shortlist")
		grace, graceProfile := f.second(t)
		f.decide(t, graceProfile, v, "shortlist")
		f.answerPage(jobPage, jobTitle)

		got := f.press(t, nil, opened{address: jobPage, title: jobTitle, text: "Invaraxis is hiring."})
		if vacancyOf(got) != float64(v) || got["linked"] != true || got["form"] != float64(v) {
			t.Fatalf("press = %v, want vacancy %d linked", got, v)
		}
		if value, source := answerOf(t, got, "email"); value != "rowan@example.test" || source != "my_data" {
			t.Errorf("email = %q from %q, want it from My data", value, source)
		}
		if f.formOf(1, v) != jobPage || f.employerPage(v) != jobPage {
			t.Errorf("form %q and employer page %q, want both %q", f.formOf(1, v), f.employerPage(v), jobPage)
		}
		if f.jobs(formread.AnswerKind, 1, v) != 1 {
			t.Errorf("answer jobs = %d, want the drafting queued once", f.jobs(formread.AnswerKind, 1, v))
		}
		if a := f.apply(t, grace, v, graceProfile); a["via"] != "via employer site" || a["url"] != jobPage {
			t.Errorf("the other account's apply action = %v, want the linked page", a)
		}
		if view := f.view(t, grace, v); view["addPage"] != false {
			t.Errorf("the other account's application view = %v, want addPage false", view)
		}

		if again := f.press(t, nil, opened{address: jobPage, title: jobTitle}); vacancyOf(again) != float64(v) || again["linked"] != nil {
			t.Errorf("second press = %v, want vacancy %d matched by address without linked", again, v)
		}
	})

	t.Run("an account with no model key of its own links and stores the form and queues no drafting", func(t *testing.T) {
		web := fetchtest.NewMap()
		f := newLinkFixOn(t, func(*db.DB) fetch.Fetcher { return web }, func(context.Context, int64) (bool, error) { return false, nil })
		f.web = web
		v := f.vacancy(t, "Platform Engineer")
		f.decide(t, 1, v, "shortlist")
		f.answerPage(jobPage, jobTitle)

		got := f.press(t, nil, opened{address: jobPage, title: jobTitle})
		if vacancyOf(got) != float64(v) || got["linked"] != true || f.formOf(1, v) != jobPage || f.jobs(formread.AnswerKind, 1, v) != 0 {
			t.Errorf("press = %v, form %q, answer jobs %d, want vacancy %d linked, the form stored and no drafting queued", got, f.formOf(1, v), f.jobs(formread.AnswerKind, 1, v), v)
		}
	})

	t.Run("a page off the company's domain that names it only in its text is linked, but a page the server reads as another page is not kept, so the next press links again", func(t *testing.T) {
		f := newLinkFix(t)
		v := f.vacancy(t, "Platform Engineer")
		f.decide(t, 1, v, "shortlist")
		const board = "https://jobs.example.org/platform-engineer"
		f.answerPage(board, "Sign in")
		p := opened{address: board, title: "Platform Engineer", text: "Invaraxis is hiring a Platform Engineer."}
		for press := 1; press <= 2; press++ {
			got := f.press(t, nil, p)
			if vacancyOf(got) != float64(v) || got["linked"] != true || f.formOf(1, v) != board || f.employerPage(v) != "" {
				t.Errorf("press %d = %v, form %q, employer page %q, want vacancy %d linked with the form stored and no employer page", press, got, f.formOf(1, v), f.employerPage(v), v)
			}
		}
	})
}

func TestAPageThatFailsTheTitleMatchStaysUnmatched(t *testing.T) {
	const other = "https://jobs.example.org/platform-engineer"
	for _, c := range []struct {
		name  string
		setup func(t *testing.T, f linkFix) (page opened, before string)
	}{
		{"two different vacancies of the same title and company in two profiles' Shortlists", func(t *testing.T, f linkFix) (opened, string) {
			insertProfile(t, f.d, 2, "Platform Engineer")
			f.decide(t, 1, f.vacancy(t, "Platform Engineer"), "shortlist")
			f.decide(t, 2, f.vacancy(t, "Platform Engineer"), "shortlist")
			return opened{address: jobPage, title: jobTitle}, ""
		}},
		{"a longer title", func(t *testing.T, f linkFix) (opened, string) {
			f.decide(t, 1, f.vacancy(t, "Platform Engineer"), "shortlist")
			return opened{address: "https://invaraxis.com/careers/senior-platform-engineer", title: "Senior Platform Engineer | Invaraxis", heading: "Senior Platform Engineer"}, ""
		}},
		{"a page naming neither the company nor its domain", func(t *testing.T, f linkFix) (opened, string) {
			f.decide(t, 1, f.vacancy(t, "Platform Engineer"), "shortlist")
			return opened{address: other, title: "Platform Engineer", text: "We are hiring."}, ""
		}},
		{"a vacancy only in Inbox", func(t *testing.T, f linkFix) (opened, string) {
			f.vacancy(t, "Platform Engineer")
			return opened{address: jobPage, title: jobTitle}, ""
		}},
		{"a vacancy dismissed, not in Shortlist", func(t *testing.T, f linkFix) (opened, string) {
			f.decide(t, 1, f.vacancy(t, "Platform Engineer"), "dismissed")
			return opened{address: jobPage, title: jobTitle}, ""
		}},
		{"a vacancy only in another account's Shortlist", func(t *testing.T, f linkFix) (opened, string) {
			_, profile := f.second(t)
			f.decide(t, profile, f.vacancy(t, "Platform Engineer"), "shortlist")
			return opened{address: jobPage, title: jobTitle}, ""
		}},
		{"a vacancy that has an employer page", func(t *testing.T, f linkFix) (opened, string) {
			v := f.vacancy(t, "Platform Engineer")
			f.decide(t, 1, v, "shortlist")
			const kept = "https://boards.example.com/invaraxis/123"
			if _, err := f.d.Exec(`INSERT INTO employer_page (vacancy, url, system, way, searched_at) VALUES (?, ?, 'site', 'web', '2026-01-02T00:00:00Z')`, v, kept); err != nil {
				t.Fatal(err)
			}
			return opened{address: jobPage, title: jobTitle}, kept
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newLinkFix(t)
			page, kept := c.setup(t, f)
			f.answerPage(page.address, page.title)
			got := f.press(t, nil, page)
			var pages string
			f.d.QueryRow(`SELECT COALESCE(group_concat(url), '') FROM employer_page`).Scan(&pages)
			if got["vacancy"] != nil || got["linked"] != nil || got["form"] != float64(0) || f.forms() != 0 || pages != kept {
				t.Errorf("press = %v, forms %d, employer pages %q, want no vacancy, no link, nothing stored and pages %q", got, f.forms(), pages, kept)
			}
		})
	}
}

func TestTheApplicationTakesTheEmployerPageAddress(t *testing.T) {
	post := func(t *testing.T, f linkFix, who *http.Cookie, v int64, address string) (map[string]any, int) {
		t.Helper()
		return f.send(t, who, http.MethodPost, fmt.Sprintf("/api/vacancies/%d/application/employer-page", v), map[string]string{"address": address})
	}
	shortlisted := func(t *testing.T, f linkFix) int64 {
		t.Helper()
		v := f.vacancy(t, "Platform Engineer")
		f.decide(t, 1, v, "shortlist")
		return v
	}
	refused := func(t *testing.T, f linkFix, v int64, out map[string]any, status int, want string) {
		t.Helper()
		if status != http.StatusUnprocessableEntity || out["error"] != want || f.employerPage(v) != "" || f.forms() != 0 || f.jobs(formread.Kind, 1, v) != 0 {
			t.Errorf("answer = %d %v, employer page %q, want 422 %q and nothing stored or queued", status, out, f.employerPage(v), want)
		}
	}

	t.Run("a job page on the company's domain is kept and its preparation is queued", func(t *testing.T) {
		f := newLinkFix(t)
		v := shortlisted(t, f)
		f.answerPage(jobPage, jobTitle)
		out, status := post(t, f, nil, v, jobPage)
		if status != http.StatusOK || out["addPage"] != false || f.employerPage(v) != jobPage {
			t.Fatalf("answer = %d %v, employer page %q, want the page kept and the view without addPage", status, out, f.employerPage(v))
		}
		if a := f.apply(t, nil, v, 1); a["via"] != "via employer site" || a["url"] != jobPage || f.jobs(formread.Kind, 1, v) != 1 {
			t.Errorf("apply action %v with %d preparation jobs, want via employer site on the page and one job", a, f.jobs(formread.Kind, 1, v))
		}
	})

	t.Run("an address on this computer is refused by the fetcher serve builds and never requested", func(t *testing.T) {
		var asked atomic.Int32
		local := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { asked.Add(1) }))
		defer local.Close()
		f := newLinkFixOn(t, func(d *db.DB) fetch.Fetcher { return fetch.New(fetch.Options{Blocks: fetch.NewDomainBlocks(d)}) }, withOwnModel)
		v := shortlisted(t, f)
		out, status := post(t, f, nil, v, local.URL)
		refused(t, f, v, out, status, "Sifty cannot open this address.")
		if asked.Load() != 0 {
			t.Errorf("the address on this computer was requested %d times", asked.Load())
		}
	})

	t.Run("the company's home page is refused as not this job's", func(t *testing.T) {
		f := newLinkFix(t)
		v := shortlisted(t, f)
		f.answerPage("https://invaraxis.com/", "Invaraxis | Careers")
		out, status := post(t, f, nil, v, "https://invaraxis.com/")
		refused(t, f, v, out, status, "This page is not the page of Platform Engineer at Invaraxis.")
	})

	t.Run("a vacancy that already has a page refuses, reads nothing, queues nothing and keeps it", func(t *testing.T) {
		f := newLinkFix(t)
		v := shortlisted(t, f)
		const kept = "https://boards.example.com/invaraxis/123"
		if _, err := f.d.Exec(`INSERT INTO employer_page (vacancy, url, system, way, searched_at) VALUES (?, ?, 'site', 'web', '2026-01-02T00:00:00Z')`, v, kept); err != nil {
			t.Fatal(err)
		}
		f.answerPage(jobPage, jobTitle)
		out, status := post(t, f, nil, v, jobPage)
		if status != http.StatusUnprocessableEntity || out["error"] != "This role already has an employer page." || f.employerPage(v) != kept || len(f.web.Requests()) != 0 || f.jobs(formread.Kind, 1, v) != 0 {
			t.Errorf("answer = %d %v, employer page %q, requests %v, jobs %d, want 422, %q kept, nothing read and nothing queued", status, out, f.employerPage(v), f.web.Requests(), f.jobs(formread.Kind, 1, v), kept)
		}
	})

	t.Run("a found e-mail address stays when the page is kept", func(t *testing.T) {
		f := newLinkFix(t)
		v := shortlisted(t, f)
		if _, err := f.d.Exec(`INSERT INTO employer_page (vacancy, url, system, way, searched_at, email) VALUES (?, '', '', '', '2026-01-02T00:00:00Z', 'jobs@invaraxis.com')`, v); err != nil {
			t.Fatal(err)
		}
		f.answerPage(jobPage, jobTitle)
		if _, status := post(t, f, nil, v, jobPage); status != http.StatusOK {
			t.Fatalf("status %d, want 200", status)
		}
		var email string
		f.d.QueryRow(`SELECT email FROM employer_page WHERE vacancy=?`, v).Scan(&email)
		if f.employerPage(v) != jobPage || email != "jobs@invaraxis.com" {
			t.Errorf("employer page %q with e-mail %q, want the page kept and the e-mail still jobs@invaraxis.com", f.employerPage(v), email)
		}
	})

	t.Run("another account's vacancy is not found, nothing is read or stored", func(t *testing.T) {
		f := newLinkFix(t)
		grace, profile := f.second(t)
		v := f.vacancy(t, "Platform Engineer")
		f.decide(t, profile, v, "shortlist")
		f.answerPage(jobPage, jobTitle)
		if out, status := post(t, f, nil, v, jobPage); status != http.StatusNotFound || f.employerPage(v) != "" || len(f.web.Requests()) != 0 || f.jobs(formread.Kind, 1, v) != 0 {
			t.Errorf("answer = %d %v, employer page %q, requests %v, want 404 and nothing read, stored or queued", status, out, f.employerPage(v), f.web.Requests())
		}
		if _, status := post(t, f, grace, v, jobPage); status != http.StatusOK || f.employerPage(v) != jobPage {
			t.Errorf("the holding account's answer = %d with employer page %q, want 200 and the page kept", status, f.employerPage(v))
		}
	})
}
