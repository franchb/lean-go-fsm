package durable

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
// uploads, DeliverAny reports the earliest deadline.
type DeliveryDeferredError struct {
	RetryAt time.Time
}

func (e *DeliveryDeferredError) Error() string {
	return fmt.Sprintf("delivery deferred until %s", e.RetryAt.Format(time.RFC3339Nano))
}

// A live claim always has a random 16-byte token. A deferred claim has an
// empty token and no owner. Older lease-aware workers honor either expiry.
func (s *Store) deferDelivery(ctx context.Context, claim *deliveryClaim, delay time.Duration) error {
	id := claim.delivery.ID
	var retryAt time.Time
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		now := s.options.Now()
		retryAt = now.Add(delay).UTC()
		return requireCurrentClaim(tx.ExecContext(ctx,
			`UPDATE delivery_claims SET token = X'', expires_sec = ?, expires_nsec = ?`+currentClaim,
			retryAt.Unix(), retryAt.Nanosecond(), id.UploadID, id.Version, id.Index,
			claim.token, now.Unix(), now.Nanosecond()))
	})
	if err != nil {
		return err
	}
	return &DeliveryDeferredError{RetryAt: retryAt}
}

// Called after finding no available head, in the same write transaction.
// A live handler can finish early, so callers should keep polling in that case.
func blockedDelivery(ctx context.Context, tx *sql.Tx, uploadID *string, now time.Time) error {
	query := `SELECT token = X'' AS deferred, expires_sec, expires_nsec FROM delivery_claims
		WHERE (expires_sec, expires_nsec) > (?, ?)`
	args := []any{now.Unix(), now.Nanosecond()}
	if uploadID != nil {
		query += " AND upload_id = ?"
		args = append(args, *uploadID)
	}
	query += " ORDER BY deferred, expires_sec, expires_nsec LIMIT 1"
	var deferred bool
	var sec, nsec int64
	if err := tx.QueryRowContext(ctx, query, args...).Scan(&deferred, &sec, &nsec); err != nil {
		return err
	}
	if deferred {
		return &DeliveryDeferredError{RetryAt: time.Unix(sec, nsec).UTC()}
	}
	return ErrDeliveryInFlight
}
