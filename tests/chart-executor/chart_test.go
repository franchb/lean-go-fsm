package transfer_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	m "example.org/chart-executor/machine"
)

// The log observes actual methods. Only successful commits persist staged
// mutations and the entire configuration, including the remembered leaf.
type store struct {
	snapshot []byte
	durable  []string
	calls    []string
	fail     string
}

var rejected = errors.New("local failure")

type transaction struct {
	db     *store
	staged []string
}

func (tx *transaction) write(name string) error {
	tx.db.calls = append(tx.db.calls, name)
	if tx.db.fail == name {
		return rejected
	}
	tx.staged = append(tx.staged, name)
	return nil
}

func (tx *transaction) Open(context.Context) error    { return tx.write("open") }
func (tx *transaction) Prepare(context.Context) error { return tx.write("prepare") }
func (tx *transaction) Release(context.Context) error { return tx.write("release") }
func (tx *transaction) Stop(context.Context) error    { return tx.write("stop") }
func (tx *transaction) Close(context.Context) error   { return tx.write("close") }
func (tx *transaction) Record(context.Context) error  { return tx.write("record") }

func (db *store) Send(context.Context) error {
	db.calls = append(db.calls, "send")
	return nil
}

func (db *store) Watch(context.Context) error {
	db.calls = append(db.calls, "watch")
	return nil
}

func (db *store) NotifyPause(context.Context) error {
	db.calls = append(db.calls, "notifyPause")
	return nil
}

func (db *store) open(_ context.Context, evaluate func(*m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
	var saved *m.State
	if db.snapshot != nil {
		saved = new(m.State)
		if err := json.Unmarshal(db.snapshot, saved); err != nil {
			return m.RolledBack, err
		}
	}
	tx := &transaction{db: db}
	d, err := evaluate(saved, tx)
	if err != nil || !d.Handled {
		db.calls = append(db.calls, "rollback")
		return m.RolledBack, err
	}
	data, err := json.Marshal(d.State)
	if err != nil {
		return m.RolledBack, err
	}
	db.snapshot = data
	db.durable = append(db.durable, tx.staged...)
	db.calls = append(db.calls, "commit")
	return m.Committed, nil
}

func (db *store) run(ctx context.Context, evaluate func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
	return db.open(ctx, func(saved *m.State, local m.LocalHandlers) (m.Decision, error) {
		if saved == nil {
			return m.Decision{}, errors.New("missing instance")
		}
		return evaluate(*saved, local)
	})
}

func (db *store) check(t *testing.T, want ...string) {
	t.Helper()
	if !slices.Equal(db.calls, want) {
		t.Fatalf("calls %v, want %v", db.calls, want)
	}
	db.calls = nil
}

func TestLifecycle(t *testing.T) {
	db := &store{}
	start, err := m.ExecuteStart(t.Context(), db.open, db)
	if err != nil || !start.Handled || start.Commit != m.Committed || !m.InState(start.State, m.NodeSending()) ||
		!slices.Equal(start.Actions, []m.Action{m.ActionOpen(), m.ActionPrepare(), m.ActionSend()}) {
		t.Fatal(start, err)
	}
	db.check(t, "open", "prepare", "commit", "send")
	send := func(e m.Event, target m.Node, calls ...string) m.State {
		t.Helper()
		out, err := m.Execute(t.Context(), e, db.run, db)
		if err != nil || !out.Handled || out.Commit != m.Committed || !m.InState(out.State, target) {
			t.Fatal(e, out, err)
		}
		db.check(t, calls...)
		return out.State
	}
	send(m.EventSent(), m.NodeWaiting(), "commit", "watch")
	send(m.EventAgain(), m.NodeWaiting(), "release", "record", "commit", "watch")

	// Parent fallback exits the active leaf first. The second local exit
	// fails, so even the successful first mutation must be discarded.
	before, writes := slices.Clone(db.snapshot), slices.Clone(db.durable)
	db.fail = "stop"
	out, err := m.Execute(t.Context(), m.EventPause(), db.run, db)
	if !errors.Is(err, rejected) || out.Commit != m.RolledBack || !slices.Equal(db.snapshot, before) ||
		!slices.Equal(db.durable, writes) {
		t.Fatal(out, err, db)
	}
	db.check(t, "release", "stop", "rollback")
	db.fail = ""
	paused := send(m.EventPause(), m.NodePaused(), "release", "stop", "close", "record", "commit", "notifyPause")

	// Restart from just the stored bytes. Restore emits nothing, while
	// resume enters the remembered waiting leaf instead of default sending.
	db = &store{snapshot: slices.Clone(db.snapshot)}
	restored, err := m.ExecuteStart(t.Context(), db.open, db)
	if err != nil || restored.Handled || restored.Commit != m.RolledBack ||
		restored.State != paused || len(restored.Actions) != 0 {
		t.Fatal(restored, err)
	}
	db.check(t, "rollback")
	send(m.EventResume(), m.NodeWaiting(), "open", "prepare", "commit", "watch")
}

func TestStartupRollback(t *testing.T) {
	db := &store{fail: "prepare"}
	out, err := m.ExecuteStart(t.Context(), db.open, db)
	if !errors.Is(err, rejected) || out.Commit != m.RolledBack || db.snapshot != nil || len(db.durable) != 0 {
		t.Fatal(out, err, db)
	}
	db.check(t, "open", "prepare", "rollback")
}

func TestStartupRequiresConfirmedCommit(t *testing.T) {
	for _, status := range []m.CommitStatus{m.RolledBack, m.Indeterminate} {
		db := &store{}
		run := func(_ context.Context, evaluate func(*m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
			d, err := evaluate(nil, &transaction{db: db})
			if err != nil || !d.Handled {
				t.Fatal(d, err)
			}
			return status, nil
		}
		out, err := m.ExecuteStart(t.Context(), run, db)
		if err == nil || out.Commit != status {
			t.Fatal(out, err)
		}
		db.check(t, "open", "prepare")
	}
}

func TestStartupRetryObservesExistingInstance(t *testing.T) {
	db := &store{}
	saved, _ := m.Step(m.Initial(), m.EventSent())
	run := func(ctx context.Context, evaluate func(*m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
		d, err := evaluate(nil, &transaction{db: db})
		if err != nil || !d.Handled {
			t.Fatal(d, err)
		}
		db.calls = append(db.calls, "rollback")
		// A different creator won. The retry must discard our old suffix.
		db.snapshot, err = json.Marshal(saved)
		if err != nil {
			t.Fatal(err)
		}
		return db.open(ctx, evaluate)
	}
	out, err := m.ExecuteStart(t.Context(), run, db)
	if err != nil || out.Handled || out.State != saved || out.Commit != m.RolledBack {
		t.Fatal(out, err)
	}
	db.check(t, "open", "prepare", "rollback", "rollback")
}

func TestResumePendingStartup(t *testing.T) {
	db := new(store)
	var pending []byte
	status, err := db.open(t.Context(), func(saved *m.State, local m.LocalHandlers) (m.Decision, error) {
		d, plan, err := m.StageStart(t.Context(), "transfer", "create", saved, local)
		if err == nil {
			pending, err = json.Marshal(plan)
		}
		return d, err
	})
	if err != nil || status != m.Committed {
		t.Fatal(status, err)
	}
	db.check(t, "open", "prepare", "commit")

	// Restart after creation but before sending. The stored plan is the
	// only source of the still-pending initial notification.
	db = &store{snapshot: db.snapshot}
	status, err = db.open(t.Context(), func(saved *m.State, local m.LocalHandlers) (m.Decision, error) {
		d, plan, err := m.StageStart(t.Context(), "transfer", "create", saved, local)
		if d.Handled || d.State != *saved || plan.Validate() == nil {
			t.Fatal(d, plan)
		}
		return d, err
	})
	if err != nil || status != m.RolledBack {
		t.Fatal(status, err)
	}
	db.check(t, "rollback")
	var plan m.EffectPlan
	if err = json.Unmarshal(pending, &plan); err != nil {
		t.Fatal(err)
	}
	next, err := plan.DeliverNext(t.Context(), func(key m.DeliveryKey) m.ExternalHandlers {
		if key != (m.DeliveryKey{Workflow: "transfer", Operation: "create", Ordinal: 0}) {
			t.Fatal(key)
		}
		return db
	})
	if err != nil || next.Next != len(next.Actions) {
		t.Fatal(next, err)
	}
	db.check(t, "send")
}
