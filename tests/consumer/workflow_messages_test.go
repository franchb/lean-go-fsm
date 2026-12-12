package consumer_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	m "github.com/franchb/lean-go-fsm/examples/deploy/machine"
	q "github.com/franchb/lean-go-fsm/sqliteoutbox"
	msg "github.com/franchb/lean-go-fsm/workflowmsg"
)

func TestCausalWorkflowMessages(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "runs.db")
	open := func() *q.Queue[string] {
		db, err := q.Open(path, "runs", func(kind string, _ []byte) (string, error) { return kind, nil }, q.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	db := open()
	write := func(fn func(*sql.Tx) error) {
		t.Helper()
		if err := db.Transaction(ctx, fn); err != nil {
			t.Fatal(err)
		}
	}
	const run = "receiver/1"
	first := msg.ID{InstanceID: "sender/1", Version: 1}
	second := msg.ID{InstanceID: "sender/2", Version: 1}
	write(func(tx *sql.Tx) error {
		if err := msg.Install(ctx, tx); err != nil {
			return err
		}
		raw, err := json.Marshal(m.Initial())
		if err != nil {
			return err
		}
		if _, err = tx.Exec("CREATE TABLE runs(id TEXT PRIMARY KEY, version INTEGER, state BLOB); INSERT INTO runs VALUES(?,0,?),(?,1,NULL),(?,1,NULL)", run, raw, first.InstanceID, second.InstanceID); err != nil {
			return err
		}
		if err := msg.Register(ctx, tx, run); err != nil {
			return err
		}
		if err := msg.Send(ctx, tx, first, run, nil); !errors.Is(err, msg.ErrRoute) {
			t.Fatal(err)
		}
		for i, id := range []msg.ID{first, second} {
			kind := []string{"commit", "rollback"}[i]
			if err := db.Enqueue(ctx, tx, id.InstanceID, id.Version, []q.Effect{{Kind: kind, Payload: []byte("release")}}); err != nil {
				return err
			}
			var after *msg.ID
			if i == 1 {
				after = &first
			}
			if err := msg.Send(ctx, tx, id, run, after); err != nil {
				return err
			}
		}
		return msg.Admit(ctx, tx, second)
	})
	failed := errors.New("failed receiver save")
	apply := func(tx *sql.Tx, x msg.Message) error { return applyDeploy(t, db, run, tx, x) }
	consume := func(want bool) func(*sql.Tx) error {
		return func(tx *sql.Tx) error {
			ok, err := msg.Consume(ctx, tx, run, apply)
			if err == nil && ok != want {
				t.Fatal(ok, want)
			}
			return err
		}
	}
	write(consume(false))
	write(func(tx *sql.Tx) error { return msg.Admit(ctx, tx, first) })
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open()
	write(func(tx *sql.Tx) error { return msg.Admit(ctx, tx, first) })
	if err := db.Transaction(ctx, func(tx *sql.Tx) error {
		if err := consume(true)(tx); err != nil {
			return err
		}
		return failed
	}); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	write(consume(true))
	write(consume(true))
	write(func(tx *sql.Tx) error {
		for _, id := range []msg.ID{first, second} {
			ok, err := msg.Applied(ctx, tx, id)
			if err != nil || !ok {
				t.Fatal(id, err)
			}
			if err := msg.Admit(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
	write(consume(false))
	for i := range 2 {
		checkIntentCount(t, db.DB(), run, int64(i+1), 1)
	}
	checkIntentCount(t, db.DB(), run, 3, 0)
	write(func(tx *sql.Tx) error { return msg.Retire(ctx, tx, run) })
	if err := db.Transaction(ctx, func(tx *sql.Tx) error { return msg.Admit(ctx, tx, first) }); !errors.Is(err, msg.ErrRoute) {
		t.Fatal(err)
	}
}

func applyDeploy(t *testing.T, db *q.Queue[string], run string, tx *sql.Tx, x msg.Message) error {
	t.Helper()
	ctx := t.Context()
	var raw []byte
	var version int64
	if err := tx.QueryRow("SELECT state,version FROM runs WHERE id=?", run).Scan(&raw, &version); err != nil {
		return err
	}
	var state m.State
	if err := json.Unmarshal(raw, &state); err != nil {
		return err
	}
	event := m.EventCommit()
	if x.Kind == "rollback" {
		event = m.EventRollback()
	}
	if x.Receiver != run || string(x.Payload) != "release" || !m.Enabled(state, event) {
		t.Fatal(state, x)
	}
	next, actions := m.Step(state, event)
	if len(actions) != 1 {
		t.Fatal(actions)
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err = tx.Exec("UPDATE runs SET state=?,version=version+1 WHERE id=?", raw, run); err != nil {
		return err
	}
	return db.Enqueue(ctx, tx, run, version+1, []q.Effect{{Kind: actions[0].String(), Payload: x.Payload}})
}
