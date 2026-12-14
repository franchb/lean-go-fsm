package sqliteoutbox_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	q "github.com/franchb/lean-go-fsm/sqliteoutbox"
	w "github.com/franchb/lean-go-fsm/workflow"
)

func TestBlockRollsBackCallbackWrites(t *testing.T) {
	ctx := t.Context()
	queue, err := q.Open(filepath.Join(t.TempDir(), "orders.db"), "orders",
		func(_ string, b []byte) ([]byte, error) { return b, nil }, q.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer queue.Close()
	if _, err := queue.DB().Exec(`CREATE TABLE orders(id TEXT PRIMARY KEY, version INTEGER);
		INSERT INTO orders VALUES('one', 0)`); err != nil {
		t.Fatal(err)
	}
	a, err := queue.Admit(ctx, "one", "cmd", "input")
	if err != nil {
		t.Fatal(err)
	}
	_, ok, err := queue.ConsumeAny(ctx, func(tx *sql.Tx, a q.Admission) (q.CommandDecision, error) {
		if _, err := tx.Exec("UPDATE orders SET version=1"); err != nil {
			return q.CommandDecision{}, err
		}
		if err := queue.Enqueue(ctx, tx, a.InstanceID, 1, []q.Effect{{Kind: "unexpected", Payload: []byte("discard")}}); err != nil {
			return q.CommandDecision{}, err
		}
		return q.CommandDecision{}, w.Block("manual-review")
	})
	if ok || !errors.Is(err, w.ErrBlocked) {
		t.Fatal(ok, err)
	}
	var version, effects int
	if err := queue.DB().QueryRow("SELECT version, (SELECT count(*) FROM outbox) FROM orders").Scan(&version, &effects); err != nil || version != 0 || effects != 0 {
		t.Fatal(version, effects, err)
	}
	if got, found, err := queue.LookupCommand(ctx, "one", "cmd"); err != nil || !found || got != a {
		t.Fatal(got, found, err)
	}
	if _, ok, err := queue.ConsumeNext(ctx, "one", func(*sql.Tx, q.Admission) (int64, error) {
		t.Fatal("direct consumption bypassed the block")
		return 0, nil
	}); ok || err != nil {
		t.Fatal(ok, err)
	}
}
