package locate_test

import (
	"context"
	"strings"
	"testing"
	"unicode"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/fetch/fetchtest"
	"github.com/sifty-works/sifty-server/internal/locate"
)

type stubBoards struct{}

func (stubBoards) Jobs(_ context.Context, _, _ string) ([]locate.Job, error) { return nil, nil }
func (stubBoards) Posting(_ string) (string, string, bool)                   { return "", "", false }
func (stubBoards) Norm(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	b.WriteByte(' ')
	inSpace := true
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			inSpace = false
		} else if !inSpace {
			b.WriteByte(' ')
			inSpace = true
		}
	}
	if !inSpace {
		b.WriteByte(' ')
	}
	return b.String()
}
func (stubBoards) Role(_ string) string                                            { return "" }
func (stubBoards) HostJob(_ context.Context, _ string) (string, error)            { return "", fetch.ErrNotFound }

func TestLocateStep1CompanyDomain(t *testing.T) {
	for _, tc := range []struct {
		name     string
		respURL  string
		title    string
		wantWay  string
		wantLink string
	}{
		{
			name:     "redirect to company domain with matching title is accepted as listing",
			respURL:  "https://careers.acme.example/jobs/spm",
			title:    "Senior Product Manager",
			wantWay:  locate.WayListing,
			wantLink: "https://careers.acme.example/jobs/spm",
		},
		{
			name:    "no redirect stays on aggregator and is not accepted as company domain",
			respURL: "",
			title:   "Senior Product Manager",
			wantWay: "",
		},
		{
			name:    "redirect to company domain with longer title is not accepted",
			respURL: "https://careers.acme.example/jobs/spm",
			title:   "Senior Product Manager — Applications open",
			wantWay: "",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			listingURL := "https://jobs.agg.example/acme/spm"
			fetcher := fetchtest.NewMap()
			fetcher.Set(listingURL, fetchtest.MapEntry{
				Response: fetch.Response{
					URL:    tc.respURL,
					Status: 200,
					Body:   []byte("<html><head><title>" + tc.title + "</title></head></html>"),
				},
			})
			f := locate.Finder{
				Fetcher: fetcher,
				Boards:  stubBoards{},
				Count:   func(_ context.Context, _ string, _ int64) error { return nil },
			}
			v := locate.Vacancy{
				Title:   "Senior Product Manager",
				Company: "Acme",
				URL:     listingURL,
			}
			link, err := f.Locate(context.Background(), v, false)
			if err != nil {
				t.Fatalf("Locate: %v", err)
			}
			if link.Way != tc.wantWay {
				t.Errorf("Way = %q, want %q", link.Way, tc.wantWay)
			}
			if tc.wantLink != "" && link.URL != tc.wantLink {
				t.Errorf("URL = %q, want %q", link.URL, tc.wantLink)
			}
		})
	}
}
