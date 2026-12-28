package upload_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	m "example.org/guard-executor/machine"
	"example.org/guard-executor/trace"
	"github.com/franchb/lean-go-fsm/gotable"
)

// Each attempt reads just the durable snapshot. Calls include failed writes,
// while durable lists only mutations committed with the machine state.
type store struct {
	snapshot       []byte
	calls, durable []string
	fail           bool
}

type guardWrites struct {
	db     *store
	writes []string
}

var writeFailure = errors.New("write failed")

func (tx *guardWrites) write(name string) error {
	tx.db.calls = append(tx.db.calls, name)
	tx.writes = append(tx.writes, name)
	if tx.db.fail {
		return writeFailure
	}
	return nil
}

func (tx *guardWrites) Record(context.Context) error { return tx.write("record") }
func (tx *guardWrites) Commit(context.Context) error { return tx.write("commit") }
func (tx *guardWrites) Stop(context.Context) error   { return tx.write("stop") }

func (db *store) Start(context.Context) error {
	db.calls = append(db.calls, "start")
	return nil
}

func (db *store) Review(context.Context) error {
	db.calls = append(db.calls, "review")
	return nil
}

func (db *store) load() (*m.State, error) {
	if db.snapshot == nil {
		return nil, nil
	}
	var s m.State
	if err := json.Unmarshal(db.snapshot, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (tx *guardWrites) finish(d m.Decision, err error) (m.CommitStatus, error) {
	if err != nil || !d.Handled {
		return m.RolledBack, err
	}
	b, err := json.Marshal(d.State)
	if err != nil {
		return m.RolledBack, err
	}
	tx.db.snapshot = b
	tx.db.durable = append(tx.db.durable, tx.writes...)
	tx.db.calls = append(tx.db.calls, "persist")
	return m.Committed, nil
}

func (db *store) open(_ context.Context, evaluate func(*m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
	saved, err := db.load()
	if err != nil {
		return m.RolledBack, err
	}
	tx := &guardWrites{db: db}
	return tx.finish(evaluate(saved, tx))
}

func (db *store) run(_ context.Context, evaluate func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
	state, err := db.load()
	if err != nil {
		return m.RolledBack, err
	}
	if state == nil {
		return m.RolledBack, errors.New("missing upload")
	}
	tx := &guardWrites{db: db}
	return tx.finish(evaluate(*state, tx))
}

func (db *store) check(t *testing.T, state m.State, want ...string) {
	t.Helper()
	if len(db.snapshot) > 0 {
		var current m.State
		if err := json.Unmarshal(db.snapshot, &current); err != nil || current != state {
			t.Fatalf("stored %v, expected %v (%v)", current, state, err)
		}
	}
	if !slices.Equal(db.calls, want) {
		t.Fatalf("calls %v, want %v", db.calls, want)
	}
	db.calls = nil
}

func TestUpload(t *testing.T) {
	db := new(store)
	start, err := m.ExecuteStart(t.Context(), db.open, db)
	if err != nil || !start.Handled || start.Commit != m.Committed || !m.InState(start.State, m.NodeIdle()) {
		t.Fatal(start, err)
	}
	db.check(t, start.State, "persist")

	// begin stores both fields. A failed write must leave the original
	// snapshot untouched and cannot release the sending entry.
	before := slices.Clone(db.snapshot)
	db.fail = true
	failed, err := m.Execute(t.Context(), m.EventBeginV1V2(), db.run, db)
	if !errors.Is(err, writeFailure) || failed.Commit != m.RolledBack ||
		!slices.Equal(before, db.snapshot) || len(db.durable) != 0 {
		t.Fatal(failed, err, db)
	}
	db.check(t, start.State, "record")
	db.fail = false

	state := start.State
	send := func(event m.Event, disposition string, target m.Node, calls ...string) {
		t.Helper()
		decision := trace.Explain(state, event)
		out, err := m.Execute(t.Context(), event, db.run, db)
		if err != nil || decision.Report.Disposition != disposition || out.Handled != (disposition == gotable.GuardHandled) ||
			out.State != decision.State || !m.InState(out.State, target) || !slices.Equal(out.Actions, decision.Actions) {
			t.Fatal(event, decision, out, err)
		}
		if out.Handled {
			if out.Commit != m.Committed {
				t.Fatal(out)
			}
		} else if out.Commit != m.RolledBack || out.State != state || len(out.Actions) != 0 {
			t.Fatal(out)
		}
		state = out.State
		db.check(t, state, calls...)
	}
	send(m.EventBeginV1V2(), gotable.GuardHandled, m.NodeSending(), "record", "persist", "start")
	acknowledge := func() {
		t.Helper()
		send(m.EventAckV1V2(), gotable.GuardHandled, m.NodeSending(), "commit", "persist")
		send(m.EventAckV1V1(), gotable.GuardRefused, m.NodeSending())
		send(m.EventAckV2V2(), gotable.GuardHandled, m.NodeSending(), "persist", "review")
	}
	acknowledge()
	send(m.EventPauseV0V0(), gotable.GuardHandled, m.NodePaused(), "stop", "persist")
	send(m.EventAckV1V1(), gotable.GuardUnmatched, m.NodePaused())

	// Only the explicit resume may reenter sending. It must remember
	// both the active leaf and attempt 2, including its stale-ack refusal.
	db = &store{snapshot: slices.Clone(db.snapshot)}
	restored, err := m.ExecuteStart(t.Context(), db.open, db)
	if err != nil || restored.Handled || restored.Commit != m.RolledBack || restored.State != state || len(restored.Actions) != 0 {
		t.Fatal(restored, err)
	}
	db.check(t, state)
	send(m.EventResumeV0V0(), gotable.GuardHandled, m.NodeSending(), "persist", "start")
	acknowledge()
}

func TestRetryReevaluatesGuards(t *testing.T) {
	db := new(store)
	sending, _ := m.Step(m.Initial(), m.EventBeginV1V2())
	run := func(_ context.Context, evaluate func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
		first, err := evaluate(m.Initial(), &guardWrites{db: db})
		if err != nil || !first.Handled || !slices.Equal(first.Actions, []m.Action{m.ActionReview()}) {
			t.Fatal(first, err)
		}
		// A competing begin won. Roll back this read and evaluate again.
		second, err := evaluate(sending, &guardWrites{db: db})
		explanation := trace.Explain(sending, m.EventAckV1V1())
		if second.Handled || explanation.Report.Disposition != gotable.GuardRefused ||
			!slices.Equal(explanation.Report.Visited, []string{"sending"}) {
			t.Fatal(second, explanation)
		}
		return m.RolledBack, err
	}
	out, err := m.Execute(t.Context(), m.EventAckV1V1(), run, db)
	if err != nil || out.Handled || out.State != sending || out.Commit != m.RolledBack || len(out.Actions) != 0 {
		t.Fatal(out, err)
	}
	db.check(t, sending)
}
