package collect

import (
	"errors"
	"time"

	"github.com/sifty-works/sifty-server/internal/fetch"
	"github.com/sifty-works/sifty-server/internal/source"
)

type sourceRunRec struct {
	started time.Time
	status  string
	found   int
	newCnt  int
	refused int
	errText string
}

func sourceRunStatus(listErr error, found int) (string, string) {
	if listErr != nil {
		if errors.Is(listErr, source.ErrNothingRecognised) {
			return "error", "Nothing recognised on the page"
		}
		return "error", fetch.UserText(listErr)
	}
	if found == 0 {
		return "empty", ""
	}
	return "ok", ""
}

func needsAttention(history []sourceRunRec) bool {
	if len(history) < 3 {
		return false
	}
	for _, r := range history[:3] {
		if r.status == "ok" {
			return false
		}
	}
	return true
}
