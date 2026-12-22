package inbox_test

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/sifty-works/sifty-server/internal/db"
)

func windowFixture(t *testing.T, n int) *db.DB {
	t.Helper()
	d := openTestDB(t)
	setProfileData(t, d, nil, []string{"engineer"}, nil)
	cat := newCat(d)
	for i := 1; i <= n; i++ {
		p := post(fmt.Sprintf("https://example.com/jobs/w%03d", i), fmt.Sprintf("Engineer %03d", i), "Co")
		p.Published = testNow.AddDate(0, 0, -i)
		p.PublishedBasis = "datePosted"
		addWithSrc(t, cat, p, []string{"alpha", "beta"}[i%2])
	}
	return d
}

func orderedIDs(body map[string]any) []float64 {
	var out []float64
	for _, r := range getRows(body) {
		out = append(out, rowID(r))
	}
	return out
}

func TestWindow_NextWindowContinuesTheFirst(t *testing.T) {
	ts := newTestServer(t, windowFixture(t, 25))
	for _, sort := range []string{"newest", ""} {
		whole := orderedIDs(apiGet(t, ts, "/api/vacancies?limit=200&sort="+sort))
		if len(whole) != 25 {
			t.Fatalf("sort %q: whole list %d rows, want 25", sort, len(whole))
		}
		var joined []float64
		for offset := 0; offset < 25; offset += 10 {
			joined = append(joined, orderedIDs(apiGet(t, ts, fmt.Sprintf("/api/vacancies?limit=10&offset=%d&sort=%s", offset, sort)))...)
		}
		if !reflect.DeepEqual(joined, whole) {
			t.Errorf("sort %q: windows joined %v, want %v", sort, joined, whole)
		}
	}
}
