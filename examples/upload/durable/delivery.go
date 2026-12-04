package durable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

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
	delivery Delivery
	token    []byte
}

// DeliverNext invokes handle outside the database transaction. It returns true after
// acknowledging the oldest action, (false, nil) for an empty queue, or ErrDeliveryInFlight
// if the head is leased. An expired attempt returns ErrStaleClaim on acknowledgement.
// Handlers can receive the same ActionID again and must tolerate duplicate delivery.
func (s *Store) DeliverNext(ctx context.Context, id string, handle func(context.Context, Delivery) error) (bool, error) {
	claim, err := s.claimNext(ctx, id)
	if err != nil || claim == nil {
		return false, err
	}
	handlerErr := handle(ctx, claim.delivery)
	if err := s.finishDelivery(ctx, claim, handlerErr == nil); err != nil {
		return false, errors.Join(handlerErr, err)
	}
	return handlerErr == nil, handlerErr
}

func (s *Store) claimNext(ctx context.Context, id string) (*deliveryClaim, error) {
	var claim deliveryClaim
	claim.delivery.ID.UploadID = id
	d := &claim.delivery
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		var payload []byte
		err := tx.QueryRowContext(ctx, `SELECT version, action_index, kind, payload FROM outbox
   WHERE upload_id = ? ORDER BY version, action_index LIMIT 1`, id).Scan(&d.ID.Version, &d.ID.Index, &d.Kind, &payload)
		if err != nil {
			return err
		}
		d.Data, err = payloadDecoders.Decode(payload)
		if err != nil {
			return fmt.Errorf("decode upload %q transition %d action %d: %w", id, d.ID.Version, d.ID.Index, err)
		}

		now := s.options.Now()
		expires := now.Add(s.options.DeliveryLease)
		err = tx.QueryRowContext(ctx, `INSERT INTO delivery_claims
   (upload_id, version, action_index, token, expires_sec, expires_nsec) VALUES (?, ?, ?, randomblob(16), ?, ?)
   ON CONFLICT(upload_id, version, action_index) DO UPDATE SET
    token=excluded.token, expires_sec=excluded.expires_sec, expires_nsec=excluded.expires_nsec
   WHERE (expires_sec, expires_nsec) <= (?, ?) RETURNING token`,
			id, d.ID.Version, d.ID.Index, expires.Unix(), expires.Nanosecond(), now.Unix(), now.Nanosecond()).Scan(&claim.token)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDeliveryInFlight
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

// Consume the current token before acknowledging or releasing the row. Both writes
// roll back together if acknowledgement fails.
func (s *Store) finishDelivery(ctx context.Context, claim *deliveryClaim, acknowledge bool) error {
	id := claim.delivery.ID
	return s.transaction(ctx, func(tx *sql.Tx) error {
		now := s.options.Now()
		result, err := tx.ExecContext(ctx, `DELETE FROM delivery_claims WHERE upload_id=? AND version=? AND action_index=?
   AND token=? AND (expires_sec, expires_nsec) > (?, ?)`, id.UploadID, id.Version, id.Index, claim.token, now.Unix(), now.Nanosecond())
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrStaleClaim
		}
		if !acknowledge {
			return nil
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM outbox WHERE upload_id=? AND version=? AND action_index=?", id.UploadID, id.Version, id.Index)
		return err
	})
}
