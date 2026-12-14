package workflow

import (
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/internal/commandblock"
)

// ErrRetryScheduled means a retryable failure was durably counted. Poll
// ConsumeAny again. No business decision or effect was committed.
var ErrRetryScheduled = commandblock.ErrRetryScheduled

// WithRetryLimit counts the first attempt toward maxAttempts. Handler errors
// other than context cancellation, deadlines or explicit blocks are retryable.
// Use the same policy on each worker. The first recorded failure fixes the limit.
func WithRetryLimit(step Step, maxAttempts int64) (Step, error) {
	if step == nil || maxAttempts <= 0 {
		return nil, errors.New("retry requires a handler and positive attempt limit")
	}
	return func(raw []byte, in string) (Decision, error) {
		d, err := step(raw, in)
		return d, commandblock.Retryable(err, maxAttempts)
	}, nil
}

// RetryCount returns durable failures and the effective limit for an active
// retry cycle. Both are zero before failure, after success or after release.
func RetryCount(ctx context.Context, s Store, run, id string) (int64, int64, error) {
	db, _, err := database(s)
	if err != nil {
		return 0, 0, err
	}
	var failures, limit int64
	err = db.QueryRowContext(ctx, "SELECT failures,attempt_limit FROM fsm_attempts WHERE run=$1 AND command_id=$2", run, id).Scan(&failures, &limit)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, 0, nil
	}
	return failures, limit, err
}
