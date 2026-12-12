// Package workflowmsg delivers committed outbox actions between workflow runs
// in a shared SQLite database. Use fresh run IDs and immediate transactions.
// Return all errors to the transaction owner so partial writes roll back.
package workflowmsg

import (
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

type ID = sqliteoutbox.ActionID

// Message captures the payload from the source commit. ID is also the stable
// receiver receipt key, including when a transport repeats the admission.
type Message struct {
	ID       ID
	Receiver string
	Kind     string
	Payload  []byte
}

var ErrRoute = errors.New("unknown action, inactive receiver or invalid predecessor")

func Install(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS message_runs(
 id TEXT PRIMARY KEY NOT NULL CHECK(id<>''), active INTEGER NOT NULL DEFAULT 1);
 CREATE TABLE IF NOT EXISTS workflow_messages(
 seq INTEGER PRIMARY KEY, sender TEXT NOT NULL, version INTEGER NOT NULL, idx INTEGER NOT NULL,
 receiver TEXT NOT NULL REFERENCES message_runs(id), kind TEXT NOT NULL,payload BLOB NOT NULL,
 predecessor INTEGER REFERENCES workflow_messages(seq), admitted INTEGER NOT NULL DEFAULT 0,
 applied INTEGER NOT NULL DEFAULT 0, UNIQUE(sender,version,idx));
 CREATE INDEX IF NOT EXISTS messages_ready ON workflow_messages(receiver,seq)
 WHERE admitted=1 AND applied=0;`)
	return err
}

// Register reserves the receiving run ID for its lifetime.
func Register(ctx context.Context, tx *sql.Tx, run string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO message_runs(id) VALUES(?)", run)
	return err
}

// Retire prevents late deliveries from entering a replacement run.
func Retire(ctx context.Context, tx *sql.Tx, run string) error {
	_, err := tx.ExecContext(ctx, "UPDATE message_runs SET active=0 WHERE id=?", run)
	return err
}

const byID = "sender=? AND version=? AND idx=?"

// Send routes an action during the sender commit, after Enqueue. An optional
// predecessor must already be routed to this receiver, preventing cycles.
// The source action can subsequently leave the outbox independently.
func Send(ctx context.Context, tx *sql.Tx, id ID, receiver string, after *ID) error {
	var parent sql.NullInt64
	if after != nil {
		err := tx.QueryRowContext(ctx, "SELECT seq FROM workflow_messages WHERE receiver=? AND "+byID, receiver, after.InstanceID, after.Version, after.Index).Scan(&parent)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrRoute
		}
		if err != nil {
			return err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO workflow_messages(sender,version,idx,receiver,kind,payload,predecessor)
 SELECT upload_id,version,action_index,?,kind,payload,? FROM outbox
 WHERE upload_id=? AND version=? AND action_index=? AND EXISTS
 (SELECT 1 FROM message_runs WHERE id=? AND active=1)`, receiver, parent, id.InstanceID, id.Version, id.Index, receiver)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrRoute
	}
	return err
}

// Admit records a delivery by its immutable source identity. Repeated delivery
// succeeds without clearing the receiver's applied bit.
func Admit(ctx context.Context, tx *sql.Tx, id ID) error {
	res, err := tx.ExecContext(ctx, "UPDATE workflow_messages SET admitted=1 WHERE "+byID+
		" AND EXISTS(SELECT 1 FROM message_runs WHERE id=receiver AND active=1)", id.InstanceID, id.Version, id.Index)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrRoute
	}
	return err
}

// Consume applies the oldest ready message, skipping any blocked by a
// predecessor. The callback must save state and intents in tx. A false
// result means no ready message. External effects belong after commit.
func Consume(ctx context.Context, tx *sql.Tx, run string, apply func(*sql.Tx, Message) error) (bool, error) {
	var m Message
	err := tx.QueryRowContext(ctx, `UPDATE workflow_messages SET applied=1 WHERE seq=(
 SELECT m.seq FROM workflow_messages m JOIN message_runs r ON r.id=m.receiver
 LEFT JOIN workflow_messages p ON p.seq=m.predecessor
 WHERE m.receiver=? AND r.active=1 AND m.admitted=1 AND m.applied=0
 AND (m.predecessor IS NULL OR p.applied=1) ORDER BY m.seq LIMIT 1)
 RETURNING sender,version,idx,receiver,kind,payload`, run).Scan(&m.ID.InstanceID, &m.ID.Version, &m.ID.Index, &m.Receiver, &m.Kind, &m.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := apply(tx, m); err != nil {
		return false, err
	}
	return true, nil
}

// Applied reads a durable receiver receipt. An unknown ID has no receipt.
func Applied(ctx context.Context, tx *sql.Tx, id ID) (bool, error) {
	var yes bool
	err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM workflow_messages WHERE applied=1 AND "+byID+")", id.InstanceID, id.Version, id.Index).Scan(&yes)
	return yes, err
}
