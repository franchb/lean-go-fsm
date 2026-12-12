package workflowmsg

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"

	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// Port describes one versioned payload and the required predecessor kind
// for each message. An empty predecessor starts an independent chain.
type Port[T any] struct {
	Schema string
	After  map[string]string
}

// Link binds a sender's guarantees to a receiver's assumptions before
// generating outbox effects. Its table is private and immutable.
type Link[T any] struct {
	schema string
	after  map[string]string
}

var ErrPort = errors.New("incompatible workflow port")

func Connect[T any](out, in Port[T]) (*Link[T], error) {
	if out.Schema == "" || out.Schema != in.Schema || len(out.After) == 0 {
		return nil, ErrPort
	}
	for kind, parent := range out.After {
		required, ok := in.After[kind]
		if kind == "" || !ok || parent != required {
			return nil, fmt.Errorf("%w: %q requires %q", ErrPort, kind, parent)
		}
		seen := map[string]bool{}
		for p := parent; p != ""; {
			next, found := out.After[p]
			if !found || seen[p] {
				return nil, fmt.Errorf("%w: missing or cyclic prerequisite %q", ErrPort, p)
			}
			seen[p] = true
			p = next
		}
	}
	return &Link[T]{out.Schema, maps.Clone(out.After)}, nil
}

type wire[T any] struct {
	Schema string
	Body   T
}

// Effect encodes the action for Queue.Enqueue in the sender transaction.
func (l *Link[T]) Effect(kind string, value T) (sqliteoutbox.Effect, error) {
	if _, ok := l.after[kind]; !ok {
		return sqliteoutbox.Effect{}, ErrPort
	}
	data, err := json.Marshal(wire[T]{l.schema, value})
	return sqliteoutbox.Effect{Kind: kind, Payload: data}, err
}

func (l *Link[T]) decode(kind string, payload []byte) (T, error) {
	var w wire[T]
	if err := json.Unmarshal(payload, &w); err != nil {
		return w.Body, err
	}
	e, err := l.Effect(kind, w.Body)
	if err != nil || !bytes.Equal(payload, e.Payload) {
		return w.Body, ErrPort
	}
	return w.Body, nil
}

// Route validates the persisted action and dependency before recording
// a send. The predecessor must be a prior send to this receiver.
func (l *Link[T]) Route(ctx context.Context, tx *sql.Tx, id ID, receiver string, after *ID) error {
	var kind string
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT kind,payload FROM outbox WHERE upload_id=? AND version=? AND action_index=?", id.InstanceID, id.Version, id.Index).Scan(&kind, &raw)
	if err != nil {
		return err
	}
	if _, err := l.decode(kind, raw); err != nil {
		return err
	}
	required := l.after[kind]
	if (after == nil) != (required == "") {
		return ErrPort
	}
	if after != nil {
		var actual string
		var data []byte
		err := tx.QueryRowContext(ctx, "SELECT kind,payload FROM workflow_messages WHERE receiver=? AND "+byID, receiver, after.InstanceID, after.Version, after.Index).Scan(&actual, &data)
		if err != nil {
			return err
		}
		if actual != required {
			return ErrPort
		}
		if _, err := l.decode(actual, data); err != nil {
			return err
		}
	}
	return Send(ctx, tx, id, receiver, after)
}

// Consume checks the receiver's ordering assumption again, including for
// messages sent by older producers. Return any error to the transaction owner.
func (l *Link[T]) Consume(ctx context.Context, tx *sql.Tx, run string, apply func(*sql.Tx, ID, string, T) error) (bool, error) {
	return Consume(ctx, tx, run, func(tx *sql.Tx, m Message) error {
		value, err := l.decode(m.Kind, m.Payload)
		if err != nil {
			return err
		}
		var parent sql.NullString
		var payload []byte
		err = tx.QueryRowContext(ctx, `SELECT p.kind,p.payload FROM workflow_messages m
 LEFT JOIN workflow_messages p ON p.seq=m.predecessor AND p.receiver=m.receiver AND p.applied=1
 WHERE m.sender=? AND m.version=? AND m.idx=?`, m.ID.InstanceID, m.ID.Version, m.ID.Index).Scan(&parent, &payload)
		if err != nil {
			return err
		}
		if parent.String != l.after[m.Kind] || parent.Valid != (l.after[m.Kind] != "") {
			return ErrPort
		}
		if parent.Valid {
			if _, err := l.decode(parent.String, payload); err != nil {
				return err
			}
		}
		return apply(tx, m.ID, m.Kind, value)
	})
}
