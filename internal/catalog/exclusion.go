package catalog

import (
	"context"
	"errors"
	"fmt"

	"github.com/sifty-works/sifty-server/internal/listing"
)

func (c *Catalog) Excluded(ctx context.Context, title, company, applyURL string) (bool, error) {
	if c.owners.Clauses().NotExcluded == "" {
		return false, errors.New("catalog: excluded: no exclusion clause")
	}
	identity := listing.Identity(company, title)
	n, err := c.excludedCount(ctx, c.owners.Clauses().NotExcluded, title, company, identity, applyURL)
	if err != nil {
		return false, fmt.Errorf("catalog: excluded: %w", err)
	}
	return n > 0, nil
}
