package durable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

const journalSchema = `
CREATE TABLE IF NOT EXISTS order_events(
 id TEXT NOT NULL REFERENCES orders(id),
 version INTEGER NOT NULL,
 schema INTEGER NOT NULL,
 event TEXT NOT NULL,
 accepted INTEGER NOT NULL,
 PRIMARY KEY(id,version)
);
CREATE TABLE IF NOT EXISTS order_origins(
 id TEXT PRIMARY KEY NOT NULL REFERENCES orders(id),
 version INTEGER NOT NULL,
 control BLOB NOT NULL,
 cents INTEGER NOT NULL
);`

// Intent is historical evidence. Never deliver replay output to an effect handler.
type Intent struct {
	ID     sqliteoutbox.ActionID
	Action order.Action
	Amount Amount
}

// History starts at creation, or at the first checkpoint for a pre-journal order.
type History struct {
	From     int64
	Snapshot Snapshot
	Effects  []Intent
}

// Replay validates a contiguous committed history without changing live state.
func (s *Store) Replay(ctx context.Context, id string) (History, error) {
	return s.replay(ctx, id, false)
}

// Recover repairs a missing or damaged control blob from the trusted journal.
// It writes a schema 2 checkpoint. Version, amount, receipts and delivery rows
// must still exist. Pending effects and acknowledgements are never regenerated.
func (s *Store) Recover(ctx context.Context, id string) (History, error) {
	return s.replay(ctx, id, true)
}

func (s *Store) replay(ctx context.Context, id string, repair bool) (History, error) {
	var h History
	err := s.Outbox.Transaction(ctx, func(tx *sql.Tx) error {
		var head, cents int64
		var raw []byte
		err := tx.QueryRowContext(ctx, `SELECT b.version,b.control,b.cents,o.version,o.cents
  FROM order_origins b JOIN orders o USING(id) WHERE b.id=?`, id).Scan(&h.From, &raw, &h.Snapshot.Amount.Cents, &head, &cents)
		if err != nil {
			return err
		}
		if cents != h.Snapshot.Amount.Cents || h.From < 0 {
			return errors.New("inconsistent order origin")
		}
		if err := decode(raw, &h.Snapshot); err != nil {
			return err
		}
		h.Snapshot.Version = h.From
		if err := h.fold(ctx, tx, id); err != nil {
			return err
		}
		if head != h.Snapshot.Version {
			return errors.New("incomplete order journal")
		}
		if !repair {
			return nil
		}
		raw, err = encode(h.Snapshot.State, cents, 2)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE orders SET snapshot=? WHERE id=?", raw, id)
		h.Snapshot.Schema = 2
		return err
	})
	if err != nil {
		return History{}, err
	}
	return h, nil
}

func (h *History) fold(ctx context.Context, tx *sql.Tx, id string) error {
	rows, err := tx.QueryContext(ctx, "SELECT version,schema,event,accepted FROM order_events WHERE id=? ORDER BY version", id)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v int64
		var schema int
		var input string
		var accepted bool
		if err := rows.Scan(&v, &schema, &input, &accepted); err != nil {
			return err
		}
		if schema != 1 || v != h.Snapshot.Version+1 {
			return fmt.Errorf("invalid order journal at version %d (schema %d)", v, schema)
		}
		event, err := parseEvent(input)
		if err != nil {
			return err
		}
		if order.Enabled(h.Snapshot.State, event) != accepted {
			return fmt.Errorf("decision mismatch at version %d", v)
		}
		next, actions := order.Step(h.Snapshot.State, event)
		h.Snapshot.State, h.Snapshot.Version = next, v
		for i, a := range actions {
			key := sqliteoutbox.ActionID{InstanceID: id, Version: v, Index: i}
			h.Effects = append(h.Effects, Intent{key, a, h.Snapshot.Amount})
		}
	}
	return rows.Err()
}
