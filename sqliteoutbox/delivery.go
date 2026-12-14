package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

// ActionID is stable across retries, including after process restart.
type ActionID struct {
	InstanceID string
	Version    int64
	Index      int
}

type Delivery[T any] struct {
	ID   ActionID
	Kind string
	Data T
}

// ErrDeliveryInFlight means another delivery attempt holds the oldest pending action.
var ErrDeliveryInFlight = errors.New("oldest action is in flight")

// ErrStaleClaim means the delivery attempt has expired or lost its claim.
var ErrStaleClaim = errors.New("stale delivery claim")

type deliveryClaim[T any] struct {
	store       *Queue[T]
	handlerDone atomic.Bool
	delivery    Delivery[T]
	token       []byte
}

// DeliverNext invokes handle outside the database transaction. It returns true after
// acknowledging the oldest action, (false, nil) for an empty queue, or ErrDeliveryInFlight
// if the head is leased. A deferred head returns *DeliveryDeferredError.
// A parked head returns ErrDeliveryParked. An expired attempt returns ErrStaleClaim
// on acknowledgement, deferral, or parking.
// The handler can call Renew with its context. It must tolerate duplicate delivery.
func (s *Queue[T]) DeliverNext(ctx context.Context, id string, handle func(context.Context, Delivery[T]) error) (bool, error) {
	return s.deliver(ctx, &id, handle)
}

// DeliverAny finds work across instances, leasing only the oldest action of each
// instance. It returns (false, nil) for an empty outbox and ErrDeliveryInFlight
// when no head is available and a live lease remains. If all heads are deferred,
// it returns *DeliveryDeferredError. Parked heads wait for Requeue and return
// ErrDeliveryParked when only parked heads remain. Undecodable heads stay queued while other instances
// progress. If none can be delivered, their first decode error is returned.
// The handler can call Renew with its context.
func (s *Queue[T]) DeliverAny(ctx context.Context, handle func(context.Context, Delivery[T]) error) (bool, error) {
	return s.deliver(ctx, nil, handle)
}

func (s *Queue[T]) deliver(ctx context.Context, instanceID *string, handle func(context.Context, Delivery[T]) error) (bool, error) {
	claim, err := s.claimNext(ctx, instanceID)
	if err != nil || claim == nil {
		return false, err
	}
	handlerErr := claim.callHandler(ctx, handle)
	var park parkRequest
	if errors.As(handlerErr, &park) {
		return false, s.parkDelivery(ctx, claim, park)
	}
	var delay retryAfter
	if errors.As(handlerErr, &delay) && delay > 0 {
		return false, s.deferDelivery(ctx, claim, time.Duration(delay))
	}
	if err := s.finishDelivery(ctx, claim, handlerErr == nil); err != nil {
		return false, errors.Join(handlerErr, err)
	}
	return handlerErr == nil, handlerErr
}

func (s *Queue[T]) claimNext(ctx context.Context, instanceID *string) (*deliveryClaim[T], error) {
	claim := deliveryClaim[T]{store: s}
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		d, err := s.pendingDelivery(ctx, tx, instanceID)
		if err != nil {
			return err
		}
		claim.delivery = d
		now := s.options.Now()
		expires := now.Add(s.options.DeliveryLease)
		err = tx.QueryRowContext(ctx, `INSERT INTO delivery_claims
   (upload_id, version, action_index, token, expires_sec, expires_nsec) VALUES (?, ?, ?, randomblob(16), ?, ?)
   ON CONFLICT(upload_id, version, action_index) DO UPDATE SET
    token=excluded.token, expires_sec=excluded.expires_sec, expires_nsec=excluded.expires_nsec
   WHERE park_reason IS NULL AND (expires_sec, expires_nsec) <= (?, ?) RETURNING token`,
			d.ID.InstanceID, d.ID.Version, d.ID.Index, expires.Unix(), expires.Nanosecond(), now.Unix(), now.Nanosecond()).Scan(&claim.token)
		if errors.Is(err, sql.ErrNoRows) {
			return blockedDelivery(ctx, tx, &d.ID.InstanceID, now)
		}
		if err != nil {
			return err
		}
		// Rotate on claim, including redelivery after an expired lease.
		_, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO fsm_effect_turns(run) VALUES(?)", d.ID.InstanceID)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &claim, nil
}

// The earlier-row check includes leased and undecodable rows. Neither can
// promote a later action of the same instance to head of its queue.
const availableHeads = `SELECT o.upload_id, o.version, o.action_index, o.kind, o.payload
	FROM outbox AS o JOIN fsm_effect_turns t ON t.run=o.upload_id
	WHERE NOT EXISTS (SELECT 1 FROM outbox AS earlier
		WHERE earlier.upload_id = o.upload_id
		AND (earlier.version, earlier.action_index) < (o.version, o.action_index))
	AND NOT EXISTS (SELECT 1 FROM delivery_claims AS c
		WHERE (c.upload_id, c.version, c.action_index) = (o.upload_id, o.version, o.action_index)
		AND (c.park_reason IS NOT NULL OR (c.expires_sec, c.expires_nsec) > (?, ?)))`

func (s *Queue[T]) pendingDelivery(ctx context.Context, tx *sql.Tx, instanceID *string) (Delivery[T], error) {
	now := s.options.Now()
	query := availableHeads
	args := []any{now.Unix(), now.Nanosecond()}
	if instanceID != nil {
		query += " AND o.upload_id = ?"
		args = append(args, *instanceID)
	}
	d, err := s.firstDecodable(ctx, tx, query+" ORDER BY t.ticket", args...)
	if !errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	return Delivery[T]{}, blockedDelivery(ctx, tx, instanceID, now)
}

// Decode before claiming. During a rolling upgrade a worker may be able to
// deliver another instance even when it cannot read the first head's payload.
func (s *Queue[T]) firstDecodable(ctx context.Context, tx *sql.Tx, query string, args ...any) (Delivery[T], error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return Delivery[T]{}, err
	}
	defer rows.Close()
	var decodeErr error
	for rows.Next() {
		var d Delivery[T]
		var payload []byte
		if err := rows.Scan(&d.ID.InstanceID, &d.ID.Version, &d.ID.Index, &d.Kind, &payload); err != nil {
			return Delivery[T]{}, err
		}
		d.Data, err = s.decode(d.Kind, payload)
		if err == nil {
			return d, nil
		}
		if decodeErr == nil {
			decodeErr = fmt.Errorf("decode instance %q transition %d action %d: %w", d.ID.InstanceID, d.ID.Version, d.ID.Index, err)
		}
	}
	if err := rows.Err(); err != nil {
		return Delivery[T]{}, err
	}
	if decodeErr != nil {
		return Delivery[T]{}, decodeErr
	}
	return Delivery[T]{}, sql.ErrNoRows
}

// Only the owner of the unexpired lease may renew, acknowledge, release, defer, or park it.
const currentClaim = ` WHERE upload_id = ? AND version = ? AND action_index = ?
	AND length(token) = 16 AND token = ? AND (expires_sec, expires_nsec) > (?, ?)`

func (c *deliveryClaim[T]) execCurrent(ctx context.Context, tx *sql.Tx, now time.Time, statement string, args ...any) error {
	id := c.delivery.ID
	args = append(args, id.InstanceID, id.Version, id.Index, c.token, now.Unix(), now.Nanosecond())
	result, err := tx.ExecContext(ctx, statement+currentClaim, args...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrStaleClaim
	}
	return err
}

// Consume the current token before acknowledging or releasing the row. Both writes
// roll back together if acknowledgement fails.
func (s *Queue[T]) finishDelivery(ctx context.Context, claim *deliveryClaim[T], acknowledge bool) error {
	id := claim.delivery.ID
	return s.Transaction(ctx, func(tx *sql.Tx) error {
		now := s.options.Now()
		err := claim.execCurrent(ctx, tx, now, "DELETE FROM delivery_claims")
		if err != nil {
			return err
		}
		if !acknowledge {
			return nil
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM outbox WHERE upload_id=? AND version=? AND action_index=?", id.InstanceID, id.Version, id.Index)
		if err != nil {
			return err
		}
		return turn.SQLite.DrainEffects(ctx, tx, id.InstanceID)
	})
}
