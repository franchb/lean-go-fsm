// Package durable persists the order machine and delivers its actions through
// the shared SQLite outbox. The example prices orders in US cents.
package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/franchb/lean-go-fsm/effectpayload"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// Amount is the order total captured when the transition commits.
type Amount struct {
	Cents int64 `json:"cents"`
}

var amounts = effectpayload.Decoders[Amount]{
	1: func(raw json.RawMessage) (Amount, error) {
		var a Amount
		if err := json.Unmarshal(raw, &a); err != nil {
			return Amount{}, err
		}
		if a.Cents < 1 {
			return Amount{}, errors.New("order total must be positive")
		}
		return a, nil
	},
}

// Store saves order snapshots in the same database as Outbox.
type Store struct{ Outbox *sqliteoutbox.Queue[Amount] }

func Open(path string, opts sqliteoutbox.Options) (*Store, error) {
	q, err := sqliteoutbox.Open(path, "orders", func(_ string, payload []byte) (Amount, error) {
		return amounts.Decode(payload)
	}, opts)
	if err != nil {
		return nil, err
	}
	_, err = q.DB().Exec(`CREATE TABLE IF NOT EXISTS orders (
	id TEXT PRIMARY KEY NOT NULL,
	version INTEGER NOT NULL CHECK(typeof(version) = 'integer' AND version >= 0),
	snapshot BLOB NOT NULL,
	cents INTEGER NOT NULL CHECK(cents > 0)
);` + journalSchema + `
 INSERT INTO order_origins(id,version,control,cents)
 SELECT id,version,snapshot,cents FROM orders WHERE NOT EXISTS
 (SELECT 1 FROM order_origins b WHERE b.id=orders.id)
 AND NOT EXISTS (SELECT 1 FROM order_events e WHERE e.id=orders.id);`)
	if err != nil {
		q.Close()
		return nil, err
	}
	return &Store{Outbox: q}, nil
}

func (s *Store) Close() error { return s.Outbox.Close() }

// Create saves the initial order and fixes the amount for its lifetime.
func (s *Store) Create(ctx context.Context, id string, cents int64) error {
	snapshot, err := json.Marshal(order.Initial())
	if err != nil {
		return err
	}
	return s.Outbox.Transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO orders(id,version,snapshot,cents) VALUES (?,0,?,?)", id, snapshot, cents); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "INSERT INTO order_origins(id,version,control,cents) VALUES(?,0,?,?)", id, snapshot, cents)
		return err
	})
}

// Snapshot is the committed order and its transition version.
type Snapshot struct {
	Schema  int // Storage envelope version, independent of the transition version.
	State   order.State
	Version int64
	Amount  Amount
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func load(ctx context.Context, db queryer, id string) (Snapshot, error) {
	var snap Snapshot
	var raw []byte
	err := db.QueryRowContext(ctx, "SELECT version, snapshot, cents FROM orders WHERE id=?", id).Scan(&snap.Version, &raw, &snap.Amount.Cents)
	if err != nil {
		return Snapshot{}, err
	}
	if err := decode(raw, &snap); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

func (s *Store) Load(ctx context.Context, id string) (Snapshot, error) {
	return load(ctx, s.Outbox.DB(), id)
}

// Apply commits the next version and its ordered actions together. The caller
// supplies the version it observed to avoid applying a stale command.
func (s *Store) Apply(ctx context.Context, id string, expected int64, event order.Event) error {
	return s.Outbox.Transaction(ctx, func(tx *sql.Tx) error {
		if err := s.Outbox.RequireDrained(ctx, tx, id); err != nil {
			return err
		}
		_, err := s.applyExpected(ctx, tx, id, expected, event)
		return err
	})
}

// ApplyOnce commits an event with a per-order command ID and returns its
// original version when the caller repeats it after losing a response.
func (s *Store) ApplyOnce(ctx context.Context, id, commandID string, expected int64, event order.Event) (int64, error) {
	return s.Outbox.ApplyOnceWithDecision(ctx, id, commandID, event.String(), func(tx *sql.Tx) (sqliteoutbox.CommandDecision, error) {
		return s.applyExpected(ctx, tx, id, expected, event)
	})
}

func (s *Store) applyExpected(ctx context.Context, tx *sql.Tx, id string, expected int64, event order.Event) (sqliteoutbox.CommandDecision, error) {
	old, err := load(ctx, tx, id)
	if err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	if old.Version != expected {
		return sqliteoutbox.CommandDecision{}, fmt.Errorf("order %q is at version %d, expected %d", id, old.Version, expected)
	}
	return s.applySnapshot(ctx, tx, id, old, event)
}

func (s *Store) applySnapshot(ctx context.Context, tx *sql.Tx, id string, old Snapshot, event order.Event) (sqliteoutbox.CommandDecision, error) {
	next, actions := order.Step(old.State, event)
	snapshot, err := encode(next, old.Amount.Cents, old.Schema)
	if err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	version := old.Version + 1
	accepted := order.Enabled(old.State, event)
	if _, err := tx.ExecContext(ctx, "INSERT INTO order_events(id,version,schema,event,accepted) VALUES(?,?,1,?,?)", id, version, event.String(), accepted); err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE orders SET version=?, snapshot=? WHERE id=?", version, snapshot, id); err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	payload, err := effectpayload.Encode(1, old.Amount)
	if err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	effects := make([]sqliteoutbox.Effect, 0, len(actions))
	for _, action := range actions {
		effects = append(effects, sqliteoutbox.Effect{Kind: action.String(), Payload: payload})
	}
	if err := s.Outbox.Enqueue(ctx, tx, id, version, effects); err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	return sqliteoutbox.CommandDecision{Version: version, Accepted: accepted}, nil
}

// Admit acknowledges a durable FIFO slot for an order event.
func (s *Store) Admit(ctx context.Context, id, commandID string, event order.Event) (sqliteoutbox.Admission, error) {
	return s.Outbox.Admit(ctx, id, commandID, event.String())
}

// ConsumeNext dispatches the oldest pending command at the order version read in
// its consumption transaction. Pending commands do not reserve snapshot versions.
func (s *Store) ConsumeNext(ctx context.Context, id string) (sqliteoutbox.Admission, bool, error) {
	return s.Outbox.ConsumeNextWithDecision(ctx, id, func(tx *sql.Tx, a sqliteoutbox.Admission) (sqliteoutbox.CommandDecision, error) {
		return s.dispatch(ctx, tx, a)
	})
}

// ConsumeAny dispatches a pending order command without requiring its order ID.
func (s *Store) ConsumeAny(ctx context.Context) (sqliteoutbox.Admission, bool, error) {
	return s.Outbox.ConsumeAny(ctx, func(tx *sql.Tx, a sqliteoutbox.Admission) (sqliteoutbox.CommandDecision, error) {
		return s.dispatch(ctx, tx, a)
	})
}

func (s *Store) dispatch(ctx context.Context, tx *sql.Tx, a sqliteoutbox.Admission) (sqliteoutbox.CommandDecision, error) {
	event, err := parseEvent(a.Input)
	if err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	old, err := load(ctx, tx, a.InstanceID)
	if err != nil {
		return sqliteoutbox.CommandDecision{}, err
	}
	return s.applySnapshot(ctx, tx, a.InstanceID, old, event)
}

// LookupCommand polls a pending admission or committed receipt by order and command ID.
func (s *Store) LookupCommand(ctx context.Context, id, commandID string) (sqliteoutbox.Admission, bool, error) {
	return s.Outbox.LookupCommand(ctx, id, commandID)
}
