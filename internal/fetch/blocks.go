package fetch

import (
	"time"

	"github.com/sifty-works/sifty-server/internal/db"
)

type DomainBlocks struct {
	db *db.DB
}

func NewDomainBlocks(database *db.DB) *DomainBlocks {
	return &DomainBlocks{db: database}
}

func (s *DomainBlocks) Blocked(domain string) (time.Time, bool) {
	until, err := s.blockedUntil(domain)
	if err != nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, until)
	if err != nil {
		return time.Time{}, false
	}
	return t, true
}

func (s *DomainBlocks) Block(domain string, until time.Time) {
	s.setBlock(domain, until.UTC().Format(time.RFC3339))
}
