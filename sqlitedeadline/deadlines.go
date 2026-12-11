// Package sqlitedeadline schedules named one-shot timers for workflow state
// activations. Use the workflow's SQLite write transaction for every operation.
// Commit before publishing a callback token. Return errors to the transaction
// owner so a failed transition rolls back its timers and effects together.
package sqlitedeadline

import (
	"context"
	"database/sql"
	"encoding/binary"
	"errors"

	oneshot "github.com/franchb/lean-go-fsm/deadline/machine"
)

// Owner identifies one entry into a workflow state. Persist this handle with
// the workflow snapshot. Re-entry after exit issues a fresh activation.
type Owner struct {
	Workflow   string
	State      string
	Activation int64
}

// Token identifies one arm of a name within an activation.
type Token struct {
	Owner      Owner
	Name       string
	Generation int64
}

// Pending contains the absolute due tick in the workflow's persistent clock.
type Pending struct {
	Token Token
	Due   uint64
}

// ErrInactive reports an attempt to arm a retired or unknown owner.
var ErrInactive = errors.New("deadline owner is inactive")

// Install creates the timer tables in the workflow database, including on reopen.
func Install(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS named_deadline_owners (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		workflow TEXT NOT NULL,
		state TEXT NOT NULL,
		UNIQUE(workflow, state)
	);
	CREATE TABLE IF NOT EXISTS named_deadlines (
		generation INTEGER PRIMARY KEY AUTOINCREMENT,
		owner INTEGER NOT NULL REFERENCES named_deadline_owners(id),
		name TEXT NOT NULL,
		due BLOB NOT NULL CHECK(typeof(due) = 'blob' AND length(due) = 8),
		UNIQUE(owner, name)
	);`)
	return err
}

// Enter opens an activation. A second entry for an active workflow state is
// an error. Call Exit first for a chart transition that exits and re-enters.
func Enter(ctx context.Context, tx *sql.Tx, workflow, state string) (Owner, error) {
	owner := Owner{Workflow: workflow, State: state}
	err := tx.QueryRowContext(ctx, `INSERT INTO named_deadline_owners(workflow,state)
		VALUES (?,?) RETURNING id`, workflow, state).Scan(&owner.Activation)
	return owner, err
}

const ownerID = `SELECT id FROM named_deadline_owners WHERE workflow=? AND state=? AND id=?`

// Arm schedules the absolute due tick. Arming the same name again retires the
// previous token, including when both arms specify the same instant.
func Arm(ctx context.Context, tx *sql.Tx, owner Owner, name string, due uint64) (Token, error) {
	token := Token{Owner: owner, Name: name}
	// A fixed-width big-endian BLOB preserves unsigned order over all uint64 ticks.
	err := tx.QueryRowContext(ctx, `INSERT OR REPLACE INTO named_deadlines(owner,name,due)
		SELECT id, ?, ? FROM named_deadline_owners WHERE workflow=? AND state=? AND id=?
		RETURNING generation`, name, binary.BigEndian.AppendUint64(nil, due),
		owner.Workflow, owner.State, owner.Activation).Scan(&token.Generation)
	if errors.Is(err, sql.ErrNoRows) {
		return Token{}, ErrInactive
	}
	return token, err
}

// Cancel removes a named timer in this activation. An obsolete owner is a no-op.
func Cancel(ctx context.Context, tx *sql.Tx, owner Owner, name string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM named_deadlines WHERE owner=(`+ownerID+`) AND name=?`,
		owner.Workflow, owner.State, owner.Activation, name)
	return err
}

// Exit retires the activation and all its timers. Repeating an old exit leaves
// a later activation intact.
func Exit(ctx context.Context, tx *sql.Tx, owner Owner) error {
	args := []any{owner.Workflow, owner.State, owner.Activation}
	if _, err := tx.ExecContext(ctx, `DELETE FROM named_deadlines WHERE owner=(`+ownerID+`)`, args...); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM named_deadline_owners WHERE workflow=? AND state=? AND id=?`, args...)
	return err
}

// Next finds the first pending timer for a workflow, including a future one.
// Equal due ticks are ordered by committed arm order. A worker can call Next
// on reopen to schedule the original instant or immediately consume an overdue timer.
func Next(ctx context.Context, tx *sql.Tx, workflow string) (Pending, bool, error) {
	var p Pending
	var tick []byte
	p.Token.Owner.Workflow = workflow
	err := tx.QueryRowContext(ctx, `SELECT o.state, o.id, t.name, t.generation, t.due
		FROM named_deadline_owners o JOIN named_deadlines t ON t.owner=o.id
		WHERE o.workflow=? ORDER BY t.due, t.generation LIMIT 1`, workflow).
		Scan(&p.Token.Owner.State, &p.Token.Owner.Activation, &p.Token.Name, &p.Token.Generation, &tick)
	if errors.Is(err, sql.ErrNoRows) {
		return Pending{}, false, nil
	}
	if err != nil {
		return Pending{}, false, err
	}
	p.Due = binary.BigEndian.Uint64(tick)
	return p, true, nil
}

// Consume accepts the next due token once. On true, advance the workflow and
// record its timeout effects in tx. A stale, duplicate, early or out-of-order
// callback returns false. Use Next to resume draining in scheduled order.
func Consume(ctx context.Context, tx *sql.Tx, token Token, now uint64) (bool, error) {
	p, found, err := Next(ctx, tx, token.Owner.Workflow)
	if err != nil || !found || p.Token.Owner != token.Owner || p.Token.Name != token.Name {
		return false, err
	}
	data := oneshot.Data{Activation: uint64(p.Token.Generation), Due: p.Due}
	_, _, actions := oneshot.StepInput(oneshot.StateArmed(), data, oneshot.InputDeliver(uint64(token.Generation), now))
	if len(actions) == 0 {
		return false, nil
	}
	_, err = tx.ExecContext(ctx, "DELETE FROM named_deadlines WHERE generation=?", token.Generation)
	return err == nil, err
}
