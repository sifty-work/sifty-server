package candidate

import (
	"context"
	"fmt"
	"strings"
)

func MoveSaid(ctx context.Context, x execer, keep int64, from []int64) error {
	if len(from) == 0 {
		return nil
	}
	ph := strings.Repeat("?,", len(from))
	args := make([]any, len(from)+1)
	args[0] = keep
	for i, id := range from {
		args[i+1] = id
	}
	if _, err := x.ExecContext(ctx,
		`UPDATE said SET vacancy=? WHERE vacancy IN (`+ph[:len(ph)-1]+`)`,
		args...); err != nil {
		return fmt.Errorf("candidate: move said: %w", err)
	}
	return nil
}
