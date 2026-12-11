package consumer_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/order/durable"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

func openOrderFile(t *testing.T, path string) *durable.Store {
	t.Helper()
	s, err := durable.Open(path, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestCommandReceiptDecisions(t *testing.T) {
	for _, tc := range []struct {
		name            string
		first           order.Event
		outcome         sqliteoutbox.CommandOutcome
		state           order.State
		shippingIntents int
	}{
		{"refused", order.EventRefund(), sqliteoutbox.OutcomeRefused, order.StateCreated(), 0},
		{"accepted", order.EventPay(), sqliteoutbox.OutcomeAccepted, order.StateShipped(), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "orders.db")
			s := openOrderFile(t, path)
			if err := s.Create(ctx, "order", 199); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Admit(ctx, "order", "first", tc.first); err != nil {
				t.Fatal(err)
			}
			pending, err := s.Admit(ctx, "order", "ship", order.EventShip())
			if err != nil || pending.Outcome != sqliteoutbox.OutcomePending || pending.Committed || pending.Sequence != 2 {
				t.Fatal(pending, err)
			}
			if got, found, err := s.LookupCommand(ctx, "order", "ship"); err != nil || !found || got != pending {
				t.Fatal(got, found, err)
			}
			if _, ok, err := s.ConsumeNext(ctx, "order"); err != nil || !ok {
				t.Fatal(ok, err)
			}
			receipt, ok, err := s.ConsumeNext(ctx, "order")
			if err != nil || !ok || receipt.Outcome != tc.outcome || !receipt.Committed || receipt.Version != 2 || receipt.Sequence != 2 {
				t.Fatal(receipt, ok, err)
			}
			if got, err := s.Load(ctx, "order"); err != nil || got.State != tc.state || got.Version != 2 {
				t.Fatal(got, err)
			}
			if err := s.Apply(ctx, "order", 2, order.EventCancel()); err != nil {
				t.Fatal(err)
			}
			if err := s.Close(); err != nil {
				t.Fatal(err)
			}

			s = openOrderFile(t, path)
			if got, found, err := s.LookupCommand(ctx, "order", "ship"); err != nil || !found || got != receipt {
				t.Fatal(got, found, err)
			}
			if got, err := s.Admit(ctx, "order", "ship", order.EventShip()); err != nil || got != receipt {
				t.Fatal(got, err)
			}
			if got, err := s.ApplyOnce(ctx, "order", "ship", 0, order.EventShip()); err != nil || got != 2 {
				t.Fatal(got, err)
			}
			if _, err := s.Admit(ctx, "order", "ship", order.EventDeliver()); !errors.Is(err, sqliteoutbox.ErrCommandReuse) {
				t.Fatal(err)
			}
			if _, ok, err := s.ConsumeNext(ctx, "order"); err != nil || ok {
				t.Fatal(ok, err)
			}
			if snap, err := s.Load(ctx, "order"); err != nil || snap.Version != 3 {
				t.Fatal(snap, err)
			}
			var count, dispatches int
			if err := s.Outbox.DB().QueryRow(`SELECT count(*),count(*) FILTER (WHERE kind=? AND action_index=0) FROM outbox WHERE upload_id='order' AND version=2`, order.ActionDispatch().String()).Scan(&count, &dispatches); err != nil || count != tc.shippingIntents || dispatches != tc.shippingIntents {
				t.Fatal(count, dispatches, err)
			}
		})
	}
}

func TestCommandReceiptOldFormat(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "orders.db")
	old, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	// Build the pre-outcome tables and both historical receipt shapes before Open migrates them.
	_, err = old.Exec(`CREATE TABLE orders (id TEXT PRIMARY KEY NOT NULL, version INTEGER NOT NULL, snapshot BLOB NOT NULL, cents INTEGER NOT NULL);
		INSERT INTO orders VALUES ('order',2,'{"version":1,"machine":"Order","state":"Order.State.Created"}',199);
		CREATE TABLE command_receipts (upload_id TEXT NOT NULL REFERENCES orders(id), command_id TEXT NOT NULL, input TEXT NOT NULL, version INTEGER NOT NULL, PRIMARY KEY(upload_id,command_id));
		CREATE TABLE command_admissions (upload_id TEXT NOT NULL REFERENCES orders(id), sequence INTEGER NOT NULL, command_id TEXT NOT NULL, input TEXT NOT NULL, pending INTEGER NOT NULL, PRIMARY KEY(upload_id,sequence), UNIQUE(upload_id,command_id));
		INSERT INTO command_admissions VALUES ('order',1,'admitted',?,0);
		INSERT INTO command_receipts VALUES ('order','direct',?,1), ('order','admitted',?,2)`, order.EventShip().String(), order.EventShip().String(), order.EventShip().String())
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	s := openOrderFile(t, path)
	for _, tc := range []struct {
		id           string
		seq, version int64
	}{{"direct", 0, 1}, {"admitted", 1, 2}} {
		r, found, err := s.LookupCommand(ctx, "order", tc.id)
		if err != nil || !found || !r.Committed || r.Outcome != sqliteoutbox.OutcomeUnknown || r.Sequence != tc.seq || r.Version != tc.version || r.Input != order.EventShip().String() {
			t.Fatal(r, found, err)
		}
	}
	for _, key := range [][2]string{{"order", "missing"}, {"other", "direct"}} {
		if _, found, err := s.LookupCommand(ctx, key[0], key[1]); err != nil || found {
			t.Fatal(key, found, err)
		}
	}
	if v, err := s.ApplyOnce(ctx, "order", "direct", 99, order.EventShip()); err != nil || v != 1 {
		t.Fatal(v, err)
	}
	if r, err := s.Admit(ctx, "order", "direct", order.EventShip()); err != nil || r.Sequence != 2 || r.Version != 1 || r.Outcome != sqliteoutbox.OutcomeUnknown {
		t.Fatal(r, err)
	}
	if _, ok, err := s.ConsumeNext(ctx, "order"); err != nil || ok {
		t.Fatal(ok, err)
	}

	if _, err := s.ApplyOnce(ctx, "order", "new", 2, order.EventPay()); err != nil {
		t.Fatal(err)
	}
	if r, found, err := s.LookupCommand(ctx, "order", "new"); err != nil || !found || r.Sequence != 0 || r.Outcome != sqliteoutbox.OutcomeAccepted || r.Version != 3 {
		t.Fatal(r, found, err)
	}
}

func TestCommandReceiptVersionOnlyCallbacks(t *testing.T) {
	ctx := t.Context()
	s := openOrderFile(t, filepath.Join(t.TempDir(), "orders.db"))
	if err := s.Create(ctx, "order", 199); err != nil {
		t.Fatal(err)
	}
	// Ship in Created leaves the snapshot in place and emits no effects.
	versionOnly := func(tx *sql.Tx) (int64, error) {
		var version int64
		err := tx.QueryRowContext(ctx, "UPDATE orders SET version=version+1 WHERE id='order' RETURNING version").Scan(&version)
		return version, err
	}
	input := order.EventShip().String()
	if v, err := s.Outbox.ApplyOnce(ctx, "order", "direct", input, versionOnly); err != nil || v != 1 {
		t.Fatal(v, err)
	}
	if _, err := s.Outbox.Admit(ctx, "order", "queued", input); err != nil {
		t.Fatal(err)
	}
	r, ok, err := s.Outbox.ConsumeNext(ctx, "order", func(tx *sql.Tx, a sqliteoutbox.Admission) (int64, error) {
		return versionOnly(tx)
	})
	if err != nil || !ok || r.Outcome != sqliteoutbox.OutcomeUnknown || r.Version != 2 {
		t.Fatal(r, ok, err)
	}
	for i, id := range []string{"direct", "queued"} {
		got, found, err := s.LookupCommand(ctx, "order", id)
		if err != nil || !found || !got.Committed || got.Outcome != sqliteoutbox.OutcomeUnknown || got.Version != int64(i+1) {
			t.Fatal(got, found, err)
		}
	}
}
