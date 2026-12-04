package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Park asks the store to hold the current action for operator repair.
// An empty or whitespace-only reason returns an ordinary handler error.
func Park(reason string) error {
	if strings.TrimSpace(reason) == "" {
		return errors.New("parking requires a reason")
	}
	return parkRequest(reason)
}

type parkRequest string

func (p parkRequest) Error() string { return fmt.Sprintf("park delivery: %s", string(p)) }

// ErrDeliveryParked reports a committed park or a queue with only parked heads.
var ErrDeliveryParked = errors.New("delivery parked for repair")

// ErrStalePark means the inspected parking occurrence is no longer current.
var ErrStalePark = errors.New("parking occurrence is no longer current")

// ParkedDelivery is an operator's view of the original outbox row. Payload is
// its stored wire JSON. ParkID identifies this occurrence, even if the same
// action is requeued and subsequently parked again.
type ParkedDelivery struct {
	ID      ActionID
	Kind    string
	Payload json.RawMessage
	Reason  string
	ParkID  string
}

// migrateParking upgrades an existing claim table inside Open's write transaction.
func migrateParking(tx *sql.Tx) error {
	var exists bool
	if err := tx.QueryRow(`SELECT EXISTS (SELECT 1 FROM pragma_table_info('delivery_claims')
		WHERE name = 'park_reason')`).Scan(&exists); err != nil || exists {
		return err
	}
	_, err := tx.Exec("ALTER TABLE delivery_claims ADD COLUMN park_reason TEXT")
	return err
}

func (s *Store) parkDelivery(ctx context.Context, claim *deliveryClaim, reason parkRequest) error {
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		now := s.options.Now()
		// Revoke the worker's 16-byte token. The explicit reason holds the
		// head indefinitely. The expiry also keeps older lease-aware workers out.
		return claim.execCurrent(ctx, tx, now, `UPDATE delivery_claims
			SET park_reason = ?, token = randomblob(32), expires_sec = ?, expires_nsec = 999999999`,
			string(reason), int64(math.MaxInt64))
	})
	if err != nil {
		return err
	}
	return ErrDeliveryParked
}

// ListParked returns parked heads ordered by upload ID, version, and action
// index. Inspection neither claims nor decodes the stored effect.
func (s *Store) ListParked(ctx context.Context) ([]ParkedDelivery, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT c.upload_id, c.version, c.action_index, o.kind,
		CAST(o.payload AS BLOB), c.park_reason, hex(c.token)
		FROM delivery_claims AS c JOIN outbox AS o USING (upload_id, version, action_index)
		WHERE c.park_reason IS NOT NULL ORDER BY c.upload_id, c.version, c.action_index`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []ParkedDelivery
	for rows.Next() {
		var p ParkedDelivery
		if err := rows.Scan(&p.ID.UploadID, &p.ID.Version, &p.ID.Index, &p.Kind, &p.Payload, &p.Reason, &p.ParkID); err != nil {
			return nil, err
		}
		result = append(result, p)
	}
	return result, rows.Err()
}

// Requeue releases exactly the parking occurrence returned by ListParked.
// The original outbox row retains its ID, payload and position.
func (s *Store) Requeue(ctx context.Context, id ActionID, parkID string) error {
	var released int
	err := s.db.QueryRowContext(ctx, `DELETE FROM delivery_claims
		WHERE upload_id = ? AND version = ? AND action_index = ?
		AND park_reason IS NOT NULL AND hex(token) = ? RETURNING 1`,
		id.UploadID, id.Version, id.Index, parkID).Scan(&released)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrStalePark
	}
	return err
}
