package revocation_test

import (
	"context"
	"errors"

	m "example.org/lean-executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

// The example keeps the committed state and local write log together in
// memory. Only successful transactions publish their staged changes.
type store struct {
	state  m.State
	writes []string
}

type command struct {
	db                  *store
	attempts            [][]fsmtest.ExecutionStep
	fail                string
	conflict, lostReply bool
}

var errHandler = errors.New("handler failed")
var errLost = errors.New("lost commit reply")

func (c *command) record(phase fsmtest.ExecutionPhase, method string) {
	i := len(c.attempts) - 1
	c.attempts[i] = append(c.attempts[i], fsmtest.ExecutionStep{Phase: phase, Action: method})
}

// Observe actual method entries, including the first failed call. Never
// infer what ran from Decision.Actions.
type transaction struct {
	cmd    *command
	staged []string
}

func (tx *transaction) write(method string) error {
	tx.cmd.record(fsmtest.Transactional, method)
	if tx.cmd.fail == method {
		return errHandler
	}
	tx.staged = append(tx.staged, method)
	return nil
}

func (tx *transaction) Invalidate(context.Context) error      { return tx.write("Invalidate") }
func (tx *transaction) Unshare(context.Context) error         { return tx.write("Unshare") }
func (tx *transaction) BeginRevocation(context.Context) error { return tx.write("BeginRevocation") }

func (c *command) RequestRevocation(context.Context) error {
	c.record(fsmtest.AfterCommitCall, "RequestRevocation")
	if c.fail == "RequestRevocation" {
		return errHandler
	}
	return nil
}

func (c *command) run(_ context.Context, decide func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
	for {
		c.attempts = append(c.attempts, nil)
		tx := &transaction{cmd: c}
		d, err := decide(c.db.state, tx)
		if err != nil || !d.Handled {
			c.record(fsmtest.RolledBack, "")
			return m.RolledBack, err
		}
		if c.conflict && len(c.attempts) == 1 {
			c.record(fsmtest.RolledBack, "")
			// A competing expiry wins. The retry must reload its state.
			c.db.state = m.StateExpired()
			continue
		}
		c.db.state = d.State
		c.db.writes = append(c.db.writes, tx.staged...)
		if c.lostReply {
			c.record(fsmtest.Indeterminate, "")
			return m.Indeterminate, errLost
		}
		c.record(fsmtest.Committed, "")
		return m.Committed, nil
	}
}

func (c *command) execute(ctx context.Context, event m.Event) (m.Execution, fsmtest.Execution, error) {
	start := len(c.db.writes)
	out, err := m.Execute(ctx, event, c.run, c)
	return out, fsmtest.Execution{Attempts: c.attempts, Committed: c.db.writes[start:]}, err
}
