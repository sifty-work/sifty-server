package main

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
)

func TestTypedEmailAddressSurvivesALaterSearch(t *testing.T) {
	const typed = "hr@acme-robotics.test"
	cases := []struct {
		name  string
		finds bool
	}{
		{"a search that finds another address", true},
		{"a search that finds nothing", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, stub := newWebFix(t, "tavily", map[string]searchAnswer{})
			id := insertFullVacancy(t, f.d, webListing, "Backend Engineer", "Acme Robotics")
			f.shortlist(t, id)
			f.searched(t, 1)
			idle := func() bool {
				var n int
				f.d.QueryRow(`SELECT count(*) FROM job WHERE kind='prepare' AND state IN ('queued','running')`).Scan(&n)
				return n == 0
			}
			waitFor(t, 5*time.Second, idle)

			path := fmt.Sprintf("/api/vacancies/%d/application/email", id)
			if _, status := apiSend(t, http.MethodPut, f.base, path, map[string]any{"address": typed}); status != http.StatusOK {
				t.Fatalf("PUT email: status %d", status)
			}
			waitFor(t, 5*time.Second, idle)

			if tc.finds {
				stub.mu.Lock()
				stub.answers[webCompany] = searchAnswer{status: 200, results: [][2]string{{"Acme Robotics", "https://acme-robotics.test/company"}}}
				stub.mu.Unlock()
				f.web.Set("https://acme-robotics.test/", fetchtest.MapEntry{Response: fetch.Response{Status: 200, ContentType: "text/html", Body: []byte(`<a href="mailto:careers@acme-robotics.test">Write to us</a>`)}})
			}
			if _, status := apiSend(t, http.MethodPost, f.base, fmt.Sprintf("/api/vacancies/%d/locate", id), map[string]any{"profile": 1}); status != http.StatusOK {
				t.Fatalf("locate: status %d", status)
			}
			f.searched(t, 2)

			view, _ := apiGet(t, f.base, fmt.Sprintf("/api/vacancies/%d/application", id))
			if view["email"] != typed {
				t.Fatalf("application = %v, want the typed address %s kept", view, typed)
			}
			if tc.finds {
				if a := f.apply(t, id); a["note"] != "Apply by e-mail: "+typed {
					t.Fatalf("apply = %v, want the typed address shown", a)
				}
			}
		})
	}
}
