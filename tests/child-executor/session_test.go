package session_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	m "example.org/child-executor/machine"
)

// Record every invocation, but persist local writes and the caller's full
// configuration together only on success.
type store struct {
	state         m.State
	writes, calls []string
	fail          string
}

type transaction struct {
	db     *store
	staged []string
}

var rejected = errors.New("exit failed")

func (tx *transaction) write(name string) error {
	tx.db.calls = append(tx.db.calls, name)
	if name == tx.db.fail {
		return rejected
	}
	tx.staged = append(tx.staged, name)
	return nil
}

func (tx *transaction) Open(context.Context) error    { return tx.write("open") }
func (tx *transaction) Release(context.Context) error { return tx.write("release") }
func (tx *transaction) Stop(context.Context) error    { return tx.write("stop") }
func (tx *transaction) Seal(context.Context) error    { return tx.write("seal") }
func (tx *transaction) Close(context.Context) error   { return tx.write("close") }

func (db *store) send(name string) error {
	db.calls = append(db.calls, name)
	return nil
}

func (db *store) Check(context.Context) error  { return db.send("check") }
func (db *store) Notify(context.Context) error { return db.send("notify") }
func (db *store) Resume(context.Context) error { return db.send("resume") }
func (db *store) Deny(context.Context) error   { return db.send("deny") }
func (db *store) Revoke(context.Context) error { return db.send("revoke") }

func (db *store) run(_ context.Context, evaluate func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
	tx := &transaction{db: db}
	d, err := evaluate(db.state, tx)
	if err != nil || !d.Handled {
		db.calls = append(db.calls, "rollback")
		return m.RolledBack, err
	}
	db.state = d.State
	db.writes = append(db.writes, tx.staged...)
	db.calls = append(db.calls, "commit")
	return m.Committed, nil
}

func (db *store) execute(t *testing.T, event m.Event, want ...string) m.State {
	t.Helper()
	db.calls = nil
	out, err := m.Execute(t.Context(), event, db.run, db)
	if err != nil || !out.Handled || out.Commit != m.Committed || out.State != db.state || !slices.Equal(db.calls, want) {
		t.Fatalf("%v: %v, %v, calls %v, want %v", event, out, err, db.calls, want)
	}
	return out.State
}

func TestCallerSurvivesRestore(t *testing.T) {
	db := &store{state: m.Initial()}
	hello := db.execute(t, m.EventProvision(), "open", "commit")
	if db.execute(t, m.EventCancel(), "commit") != hello {
		t.Fatal("child stay took the owner fallback")
	}
	db.calls = nil
	refusal, err := m.Execute(t.Context(), m.EventAccept(), db.run, db)
	if err != nil || refusal.Handled || refusal.Commit != m.RolledBack || db.state != hello ||
		!slices.Equal(db.calls, []string{"rollback"}) {
		t.Fatal(refusal, err, db)
	}
	first := db.execute(t, m.EventAdvance(), "commit", "check")
	db = &store{state: m.Initial()}
	second := db.execute(t, m.EventConnect(), "open", "commit", "check")
	if first == second {
		t.Fatal("proof state lost its call site")
	}
	for _, tc := range []struct {
		name                   string
		from, accepted, failed m.State
		notify                 string
	}{
		{"setup", first, m.StateEnrolled(), m.StateDenied(), "notify"},
		{"reconnect", second, m.StateOnline(), m.StateOffline(), "resume"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snapshot, err := json.Marshal(tc.from)
			if err != nil {
				t.Fatal(err)
			}
			restore := func() *store {
				db := new(store)
				if err := json.Unmarshal(snapshot, &db.state); err != nil {
					t.Fatal(err)
				}
				return db
			}
			if dst := restore().execute(t, m.EventAccept(), "release", "stop", "seal", "close", "commit", tc.notify); dst != tc.accepted {
				t.Fatal(dst)
			}
			if dst := restore().execute(t, m.EventReject(), "release", "stop", "close", "commit", "deny"); dst != tc.failed {
				t.Fatal(dst)
			}
			if dst := restore().execute(t, m.EventCancel(), "release", "stop", "close", "commit", "revoke"); dst != tc.failed {
				t.Fatal(dst)
			}
		})
	}
}

func TestFailedExit(t *testing.T) {
	for _, tc := range []struct {
		exit  string
		event m.Event
		want  []string
	}{
		{"stop", m.EventAccept(), []string{"release", "stop", "rollback"}},
		{"close", m.EventCancel(), []string{"release", "stop", "close", "rollback"}},
	} {
		t.Run(tc.exit, func(t *testing.T) {
			db := &store{state: m.Initial()}
			before := db.execute(t, m.EventConnect(), "open", "commit", "check")
			db.calls, db.fail = nil, tc.exit
			out, err := m.Execute(t.Context(), tc.event, db.run, db)
			if !errors.Is(err, rejected) || out.Commit != m.RolledBack || db.state != before ||
				!slices.Equal(db.writes, []string{"open"}) || !slices.Equal(db.calls, tc.want) {
				t.Fatal(out, err, db)
			}
			// A failed attempt also cannot create a deliverable plan.
			_, pending, err := m.Stage(t.Context(), "session", "attempt", before, tc.event, &transaction{db: db})
			if !errors.Is(err, rejected) || pending.Validate() == nil || len(pending.Actions) != 0 {
				t.Fatal(pending, err)
			}
			db.fail = ""
			if dst := db.execute(t, m.EventAccept(), "release", "stop", "seal", "close", "commit", "resume"); dst != m.StateOnline() {
				t.Fatal(dst)
			}
		})
	}
}
