package sqliteoutbox

import (
	"context"
	"database/sql"
	"fmt"
	"time"
)

// RetryAfter asks the store to retry the current action after delay, measured
// from when it handles the request. A nonpositive delay permits immediate retry.
// A handler may wrap this error with %w.
func RetryAfter(delay time.Duration) error { return retryAfter(delay) }

type retryAfter time.Duration

func (r retryAfter) Error() string { return fmt.Sprintf("retry after %s", time.Duration(r)) }

// DeliveryDeferredError reports a committed retry deadline. Before the deadline,
// the same error is returned without invoking the handler. For several deferred
// instances, DeliverAny reports the earliest deadline.
type DeliveryDeferredError struct {
	RetryAt time.Time
}

func (e *DeliveryDeferredError) Error() string {
	return fmt.Sprintf("delivery deferred until %s", e.RetryAt.Format(time.RFC3339Nano))
}

// A live claim always has a random 16-byte token. A deferred claim has an
// empty token and no owner. Older lease-aware workers honor either expiry.
func (s *Queue[T]) deferDelivery(ctx context.Context, claim *deliveryClaim[T], delay time.Duration) error {
	var retryAt time.Time
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		now := s.options.Now()
		retryAt = now.Add(delay).UTC()
		return claim.execCurrent(ctx, tx, now, `UPDATE delivery_claims SET token = X'', expires_sec = ?, expires_nsec = ?`,
			retryAt.Unix(), retryAt.Nanosecond())
	})
	if err != nil {
		return err
	}
	return &DeliveryDeferredError{RetryAt: retryAt}
}

// Called after finding no available head, in the same write transaction.
// A live handler can finish early, so callers should keep polling in that case.
func blockedDelivery(ctx context.Context, tx *sql.Tx, instanceID *string, now time.Time) error {
	query := `SELECT park_reason IS NOT NULL AS parked, token = X'' AS deferred,
		expires_sec, expires_nsec FROM delivery_claims
		WHERE (park_reason IS NOT NULL OR (expires_sec, expires_nsec) > (?, ?))`
	args := []any{now.Unix(), now.Nanosecond()}
	if instanceID != nil {
		query += " AND upload_id = ?"
		args = append(args, *instanceID)
	}
	query += " ORDER BY parked, deferred, expires_sec, expires_nsec LIMIT 1"
	var parked, deferred bool
	var sec, nsec int64
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&parked, &deferred, &sec, &nsec); err != nil {
		return err
	}
	if parked {
		return ErrDeliveryParked
	}
	if deferred {
		return &DeliveryDeferredError{RetryAt: time.Unix(sec, nsec).UTC()}
	}
	return ErrDeliveryInFlight
}
