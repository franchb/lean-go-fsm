package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
)

// The v2 envelope binds the amount to the same checkpoint as the control.
// The generated control snapshot inside the envelope keeps its own version.
type envelope struct {
	Schema  int             `json:"schema"`
	Control json.RawMessage `json:"control"`
	Cents   int64           `json:"cents"`
}

func encode(state order.State, cents int64, schema int) ([]byte, error) {
	raw, err := json.Marshal(state)
	if err != nil || schema == 1 {
		return raw, err
	}
	if schema != 2 || cents <= 0 {
		return nil, errors.New("invalid order envelope")
	}
	return json.Marshal(envelope{2, raw, cents})
}

func decode(raw []byte, s *Snapshot) error {
	var env envelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return err
	}
	switch env.Schema {
	case 0:
		s.Schema = 1
	case 2:
		if env.Cents != s.Amount.Cents || env.Cents <= 0 || len(env.Control) == 0 {
			return errors.New("invalid order checkpoint")
		}
		raw = env.Control
		s.Schema = 2
	default:
		return fmt.Errorf("unknown order schema %d", env.Schema)
	}
	return json.Unmarshal(raw, &s.State)
}

func parseEvent(input string) (order.Event, error) {
	for _, event := range []order.Event{order.EventPay(), order.EventShip(), order.EventDeliver(), order.EventCancel(), order.EventRefund()} {
		if event.String() == input {
			return event, nil
		}
	}
	return order.Event{}, fmt.Errorf("unknown order command %q", input)
}

// Upgrade validates the pending FIFO and rewrites only the snapshot. Stop old
// binaries before upgrading. Timer owners, arm IDs, command IDs, receipts and
// undelivered effects retain their exact persisted identities.
func (s *Store) Upgrade(ctx context.Context, id string) error {
	return s.Outbox.Transaction(ctx, func(tx *sql.Tx) error {
		old, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT input FROM command_admissions WHERE upload_id=? AND pending=1 ORDER BY sequence", id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var input string
			if err := rows.Scan(&input); err != nil {
				return err
			}
			if _, err := parseEvent(input); err != nil {
				return err
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if old.Schema == 2 {
			return nil
		}
		raw, err := encode(old.State, old.Amount.Cents, 2)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE orders SET snapshot=? WHERE id=?", raw, id)
		return err
	})
}
