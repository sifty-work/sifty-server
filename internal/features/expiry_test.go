package features

import (
	"testing"
	"time"
)

func TestNoFlagIsPastItsExpiry(t *testing.T) {
	today := time.Now().Format("2006-01-02")
	for _, flag := range Registry {
		if _, err := time.Parse("2006-01-02", flag.Expires); err != nil {
			t.Errorf("the feature %s has the expiry %q, want a date as YYYY-MM-DD", flag.Name, flag.Expires)
			continue
		}
		if flag.Expires < today {
			t.Errorf("the feature %s expired on %s: remove the flag and its branches", flag.Name, flag.Expires)
		}
	}
}
