package commandblock

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

const RetrySchema = `
CREATE TABLE IF NOT EXISTS fsm_attempts (
 run TEXT NOT NULL, command_id TEXT NOT NULL,
 failures BIGINT NOT NULL CHECK(failures>0), attempt_limit BIGINT NOT NULL CHECK(attempt_limit>0),
 PRIMARY KEY(run,command_id));`

var ErrRetryScheduled = errors.New("command scheduled for retry")

type retryRequest struct {
	cause error
	limit int64
}

func (e *retryRequest) Error() string { return e.cause.Error() }
func (e *retryRequest) Unwrap() error { return e.cause }

func Retryable(err error, limit int64) error {
	if err == nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return err
	}
	if _, ok := errors.AsType[request](err); ok {
		return err
	}
	if _, ok := errors.AsType[*retryRequest](err); ok {
		return err
	}
	return &retryRequest{cause: err, limit: limit}
}

// Failure returns a notification to send only after commit, or a transaction
// error. Only intentional blocks and opted-in failures can commit metadata.
func Failure(ctx context.Context, tx *sql.Tx, q turn.Queue, run, id string, seq int64, cause error) (error, error) {
	block, permanent := FromError(cause, run, id, seq)
	retry, limited := errors.AsType[*retryRequest](cause)
	if !permanent && !limited {
		return nil, cause
	}
	if q == turn.SQLite {
		// Queue callbacks can write through tx. Undo even partial application writes.
		if _, err := tx.ExecContext(ctx, "ROLLBACK TO dispatch"); err != nil {
			return nil, err
		}
	}
	if !permanent {
		var failures, limit int64
		err := tx.QueryRowContext(ctx, `INSERT INTO fsm_attempts(run,command_id,failures,attempt_limit) VALUES($1,$2,1,$3)
			ON CONFLICT(run,command_id) DO UPDATE SET failures=fsm_attempts.failures+1
			RETURNING failures,attempt_limit`, run, id, retry.limit).Scan(&failures, &limit)
		if err != nil {
			return nil, err
		}
		if failures < limit {
			return fmt.Errorf("%w (%d/%d): %w", ErrRetryScheduled, failures, limit, retry.cause), q.Advance(ctx, tx, run)
		}
		block.Reason = "retry-exhausted"
	}
	return ErrBlocked, Record(ctx, tx, block)
}

func Clear(ctx context.Context, tx *sql.Tx, run, id string) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM fsm_attempts WHERE run=$1 AND command_id=$2", run, id)
	return err
}
