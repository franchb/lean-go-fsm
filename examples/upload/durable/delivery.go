package durable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// ActionID is stable across retries, including after process restart.
type ActionID struct {
	UploadID string
	Version  int64
	Index    int
}

type Delivery struct {
	ID   ActionID
	Kind string
	Data machine.Data
}

// ErrDeliveryInFlight means another delivery attempt holds the oldest pending action.
var ErrDeliveryInFlight = errors.New("oldest upload action is in flight")

// ErrStaleClaim means the delivery attempt has expired or lost its claim.
var ErrStaleClaim = errors.New("stale upload delivery claim")

type deliveryClaim struct {
	store       *Store
	handlerDone atomic.Bool
	delivery    Delivery
	token       []byte
}

// DeliverNext invokes handle outside the database transaction. It returns true after
// acknowledging the oldest action, (false, nil) for an empty queue, or ErrDeliveryInFlight
// if the head is leased. A deferred head returns *DeliveryDeferredError.
// A parked head returns ErrDeliveryParked. An expired attempt returns ErrStaleClaim
// on acknowledgement, deferral, or parking.
// The handler can call Renew with its context. It must tolerate duplicate delivery.
func (s *Store) DeliverNext(ctx context.Context, id string, handle func(context.Context, Delivery) error) (bool, error) {
	return s.deliver(ctx, &id, handle)
}

// DeliverAny finds work across uploads, leasing only the oldest action of each
// upload. It returns (false, nil) for an empty outbox and ErrDeliveryInFlight
// when no head is available and a live lease remains. If all heads are deferred,
// it returns *DeliveryDeferredError. Parked heads wait for Requeue and return
// ErrDeliveryParked when only parked heads remain. Undecodable heads stay queued while other uploads
// progress. If none can be delivered, their first decode error is returned.
// The handler can call Renew with its context.
func (s *Store) DeliverAny(ctx context.Context, handle func(context.Context, Delivery) error) (bool, error) {
	return s.deliver(ctx, nil, handle)
}

func (s *Store) deliver(ctx context.Context, uploadID *string, handle func(context.Context, Delivery) error) (bool, error) {
	claim, err := s.claimNext(ctx, uploadID)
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

func (s *Store) claimNext(ctx context.Context, uploadID *string) (*deliveryClaim, error) {
	claim := deliveryClaim{store: s}
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		d, err := s.pendingDelivery(ctx, tx, uploadID)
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
			d.ID.UploadID, d.ID.Version, d.ID.Index, expires.Unix(), expires.Nanosecond(), now.Unix(), now.Nanosecond()).Scan(&claim.token)
		if errors.Is(err, sql.ErrNoRows) {
			return blockedDelivery(ctx, tx, &d.ID.UploadID, now)
		}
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
// promote a later action of the same upload to head of its queue.
const availableHeads = `SELECT o.upload_id, o.version, o.action_index, o.kind, o.payload
	FROM outbox AS o
	WHERE NOT EXISTS (SELECT 1 FROM outbox AS earlier
		WHERE earlier.upload_id = o.upload_id
		AND (earlier.version, earlier.action_index) < (o.version, o.action_index))
	AND NOT EXISTS (SELECT 1 FROM delivery_claims AS c
		WHERE (c.upload_id, c.version, c.action_index) = (o.upload_id, o.version, o.action_index)
		AND (c.park_reason IS NOT NULL OR (c.expires_sec, c.expires_nsec) > (?, ?)))`

func (s *Store) pendingDelivery(ctx context.Context, tx *sql.Tx, uploadID *string) (Delivery, error) {
	now := s.options.Now()
	query := availableHeads
	args := []any{now.Unix(), now.Nanosecond()}
	if uploadID != nil {
		query += " AND o.upload_id = ?"
		args = append(args, *uploadID)
	}
	d, err := firstDecodable(ctx, tx, query+" ORDER BY o.rowid", args...)
	if !errors.Is(err, sql.ErrNoRows) {
		return d, err
	}
	return Delivery{}, blockedDelivery(ctx, tx, uploadID, now)
}

// Decode before claiming. During a rolling upgrade a worker may be able to
// deliver another upload even when it cannot read the first head's payload.
func firstDecodable(ctx context.Context, tx *sql.Tx, query string, args ...any) (Delivery, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return Delivery{}, err
	}
	defer rows.Close()
	var decodeErr error
	for rows.Next() {
		var d Delivery
		var payload []byte
		if err := rows.Scan(&d.ID.UploadID, &d.ID.Version, &d.ID.Index, &d.Kind, &payload); err != nil {
			return Delivery{}, err
		}
		d.Data, err = payloadDecoders.Decode(payload)
		if err == nil {
			return d, nil
		}
		if decodeErr == nil {
			decodeErr = fmt.Errorf("decode upload %q transition %d action %d: %w", d.ID.UploadID, d.ID.Version, d.ID.Index, err)
		}
	}
	if err := rows.Err(); err != nil {
		return Delivery{}, err
	}
	if decodeErr != nil {
		return Delivery{}, decodeErr
	}
	return Delivery{}, sql.ErrNoRows
}

// Only the owner of the unexpired lease may renew, acknowledge, release, defer, or park it.
const currentClaim = ` WHERE upload_id = ? AND version = ? AND action_index = ?
	AND length(token) = 16 AND token = ? AND (expires_sec, expires_nsec) > (?, ?)`

func (c *deliveryClaim) execCurrent(ctx context.Context, tx *sql.Tx, now time.Time, statement string, args ...any) error {
	id := c.delivery.ID
	args = append(args, id.UploadID, id.Version, id.Index, c.token, now.Unix(), now.Nanosecond())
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
func (s *Store) finishDelivery(ctx context.Context, claim *deliveryClaim, acknowledge bool) error {
	id := claim.delivery.ID
	return s.transaction(ctx, func(tx *sql.Tx) error {
		now := s.options.Now()
		err := claim.execCurrent(ctx, tx, now, "DELETE FROM delivery_claims")
		if err != nil {
			return err
		}
		if !acknowledge {
			return nil
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM outbox WHERE upload_id=? AND version=? AND action_index=?", id.UploadID, id.Version, id.Index)
		return err
	})
}
