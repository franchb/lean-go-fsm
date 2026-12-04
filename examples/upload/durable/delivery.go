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

// DeliverNext delivers the oldest pending action for id. It returns true when
// acknowledgement commits, and false with a nil error when the queue is empty.
// A successful handler may be called again with the same ID after a crash.
//
// The SQLite writer lock serializes workers until the handler returns. Keep the
// handler bounded and use a separate destination for effects.
func (s *Store) DeliverNext(ctx context.Context, id string, handle func(context.Context, Delivery) error) (bool, error) {
	var delivered bool
	err := s.transaction(ctx, func(tx *sql.Tx) error {
		d := Delivery{ID: ActionID{UploadID: id}}
		var data []byte
		err := tx.QueryRowContext(ctx, `SELECT version, action_index, kind, payload FROM outbox
			WHERE upload_id = ? ORDER BY version, action_index LIMIT 1`, id).
			Scan(&d.ID.Version, &d.ID.Index, &d.Kind, &data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		d.Data, err = payloadDecoders.Decode(data)
		if err != nil {
			return fmt.Errorf("decode upload %q transition %d action %d: %w", id, d.ID.Version, d.ID.Index, err)
		}
		if err := handle(ctx, d); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "DELETE FROM outbox WHERE upload_id = ? AND version = ? AND action_index = ?", id, d.ID.Version, d.ID.Index)
		delivered = err == nil
		return err
	})
	return delivered && err == nil, err
}
