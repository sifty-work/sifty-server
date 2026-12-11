package candidate

import "context"

func StoredMe(ctx context.Context, q rower, account int64) (string, error) {
	data, _, err := selectMe(ctx, q, account)
	return data, err
}
