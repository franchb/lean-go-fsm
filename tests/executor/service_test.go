package executor_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
	_ "github.com/mattn/go-sqlite3"
)

func openStore(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { db.Close() })
	return db
}

func setup(t *testing.T, path string) *sql.DB {
	t.Helper()
	db := openStore(t, path)
	// The provider records every attempt but applies a given operation once.
	_, err := db.Exec(`
		CREATE TABLE subscription(state TEXT, access, shares, requested, confirmed);
		INSERT INTO subscription VALUES ('GoCancellation.State.Active',1,0,0,0);
		CREATE TABLE history(id TEXT, action TEXT);
		CREATE TABLE attempts(id TEXT, action TEXT);
		CREATE TABLE delivered(id TEXT, action TEXT, PRIMARY KEY(id,action));
		CREATE TRIGGER dedup AFTER INSERT ON attempts BEGIN
			INSERT OR IGNORE INTO delivered VALUES(new.id,new.action);
		END;`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

type command struct {
	db                          *sql.DB
	id                          string
	mutation                    string
	retry, supersede, uncertain bool
	failAt, calls               int
	stop                        fsmtest.RecoveryPoint
	attempts                    [][]fsmtest.ExecutionStep
}

var errInjected = errors.New("handler failure")
var errLost = errors.New("commit reply lost")

func (c *command) record(step fsmtest.ExecutionStep) {
	last := len(c.attempts) - 1
	c.attempts[last] = append(c.attempts[last], step)
}

func (c *command) called(phase fsmtest.ExecutionPhase, action string) error {
	c.record(fsmtest.ExecutionStep{Phase: phase, Action: action, Args: []string{c.id}})
	c.calls++
	if c.calls == c.failAt {
		return errInjected
	}
	return nil
}

// Observe inside the actual operation. The additional history table is test
// instrumentation in the same transaction as the business writes.
type local struct {
	*command
	tx *sql.Tx
}

func (h local) apply(ctx context.Context, action, update string) error {
	if err := h.called(fsmtest.Transactional, action); err != nil {
		return err
	}
	if _, err := h.tx.ExecContext(ctx, update); err != nil {
		return err
	}
	_, err := h.tx.ExecContext(ctx, "INSERT INTO history VALUES(?,?)", h.id, action)
	return err
}

func (h local) SuspendAccess(ctx context.Context) error {
	return h.apply(ctx, "SuspendAccess", "UPDATE subscription SET access=0")
}

func (h local) RemoveShares(ctx context.Context) error {
	return h.apply(ctx, "RemoveShares", "UPDATE subscription SET shares=0")
}

func (h local) RecordCancellation(ctx context.Context) error {
	return h.apply(ctx, "RecordCancellation", "UPDATE subscription SET requested=1")
}

func (h local) RecordConfirmation(ctx context.Context) error {
	return h.apply(ctx, "RecordConfirmation", "UPDATE subscription SET confirmed=1")
}

func (c *command) deliver(ctx context.Context, action string) error {
	if err := c.called(fsmtest.AfterCommitCall, action); err != nil {
		return err
	}
	if _, err := c.db.ExecContext(ctx, "INSERT INTO attempts VALUES(?,?)", c.id, action); err != nil {
		return err
	}
	c.checkpoint(fsmtest.AfterDelivery)
	return nil
}

func (c *command) NotifyProvider(ctx context.Context) error {
	return c.deliver(ctx, "NotifyProvider")
}

func (c *command) NotifyOwner(ctx context.Context) error {
	return c.deliver(ctx, "NotifyOwner")
}

type queryer interface {
	QueryRow(string, ...any) *sql.Row
}

func state(db queryer) (string, error) {
	var name string
	err := db.QueryRow("SELECT state FROM subscription").Scan(&name)
	return name, err
}

func readState(tx *sql.Tx) (m.State, error) {
	name, err := state(tx)
	if err != nil {
		return m.State{}, err
	}
	states := map[string]m.State{
		"GoCancellation.State.Active":     m.StateActive(),
		"GoCancellation.State.Cancelling": m.StateCancelling(),
		"GoCancellation.State.Cancelled":  m.StateCancelled(),
	}
	s, ok := states[name]
	if !ok {
		return m.State{}, fmt.Errorf("unknown state %q", name)
	}
	return s, nil
}

type decide = func(m.State, m.LocalHandlers) (m.Decision, error)

// Each call to stage reloads the locked row and supplies handlers bound to
// this transaction. The generated dispatcher never sees the SQL handles.
func (c *command) stage(ctx context.Context, tx *sql.Tx, evaluate decide) (bool, error) {
	s, err := readState(tx)
	if err != nil {
		return false, err
	}
	var h m.LocalHandlers = local{c, tx}
	if c.mutation != "" {
		h = miswired{h, c.mutation}
	}
	d, err := evaluate(s, h)
	if err != nil || !d.Handled {
		return false, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE subscription SET state=?", d.State.String())
	return true, err
}

func (c *command) commit(tx *sql.Tx) (m.CommitStatus, error) {
	c.checkpoint(fsmtest.BeforeCommit)
	err := tx.Commit()
	if c.uncertain || err != nil {
		c.record(fsmtest.ExecutionStep{Phase: fsmtest.Indeterminate})
		return m.Indeterminate, errors.Join(errLost, err)
	}
	c.record(fsmtest.ExecutionStep{Phase: fsmtest.Committed})
	c.checkpoint(fsmtest.AfterCommit)
	return m.Committed, nil
}

func (c *command) run(ctx context.Context, evaluate decide) (m.CommitStatus, error) {
	for {
		tx, err := c.db.BeginTx(ctx, nil)
		if err != nil {
			return m.RolledBack, err
		}
		c.attempts = append(c.attempts, nil)
		handled, err := c.stage(ctx, tx, evaluate)
		conflict := c.retry && len(c.attempts) == 1
		if handled && err == nil && !conflict {
			return c.commit(tx)
		}
		err = errors.Join(err, tx.Rollback())
		c.record(fsmtest.ExecutionStep{Phase: fsmtest.RolledBack})
		if !handled || err != nil {
			return m.RolledBack, err
		}
		// A competing write between attempts can make the retry ineligible.
		if c.supersede {
			_, err := c.db.ExecContext(ctx, "UPDATE subscription SET state=?,access=0,requested=1,confirmed=1", m.StateCancelled().String())
			if err != nil {
				return m.RolledBack, err
			}
		}
	}
}

// SQLite returns ordered JSON aggregates as text, including [] on no rows.
type logEntries []string

func (l *logEntries) Scan(value any) error {
	text, ok := value.(string)
	if !ok {
		return fmt.Errorf("expected a SQLite JSON array, got %T", value)
	}
	return json.Unmarshal([]byte(text), l)
}

func (c *command) observe() (fsmtest.Execution, error) {
	var history logEntries
	err := c.db.QueryRow("SELECT json_group_array(action ORDER BY rowid) FROM history WHERE id=?", c.id).Scan(&history)
	return fsmtest.Execution{Attempts: c.attempts, Committed: history}, err
}
