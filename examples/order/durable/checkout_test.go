package durable_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/order/durable"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

type delivery = sqliteoutbox.Delivery[durable.Amount]

func openOrder(t *testing.T, dir string, now func() time.Time) *durable.Store {
	t.Helper()
	s, err := durable.Open(filepath.Join(dir, "orders.db"), sqliteoutbox.Options{Now: now, DeliveryLease: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func wantDelivery(version int64, index int, action order.Action) delivery {
	return delivery{ID: sqliteoutbox.ActionID{InstanceID: "checkout", Version: version, Index: index}, Kind: action.String(), Data: durable.Amount{Cents: 4200}}
}

// A separate database models a processor that atomically applies each logical
// effect once. Repeated requests increase the attempt count on the same receipt.
func processor(t *testing.T, dir string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(dir, "processor.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS receipts (
   instance TEXT, version INTEGER, idx INTEGER, kind TEXT, cents INTEGER, attempts INTEGER,
   PRIMARY KEY(instance, version, idx)
 )`)
	if err != nil {
		t.Fatal(err)
	}
	return db
}

func accept(ctx context.Context, db *sql.DB, d delivery) error {
	_, err := db.ExecContext(ctx, `INSERT INTO receipts VALUES (?,?,?,?,?,1)
  ON CONFLICT(instance,version,idx) DO UPDATE SET attempts=attempts+1`,
		d.ID.InstanceID, d.ID.Version, d.ID.Index, d.Kind, d.Data.Cents)
	return err
}

const crashAfterCharge = 73

// The parent restarts delivery at lease expiry after this worker exits inside the handler.
func TestCheckoutWorker(t *testing.T) {
	dir := os.Getenv("FSM_ORDER_CRASH_DIR")
	if dir == "" {
		t.Skip("subprocess only")
	}
	s := openOrder(t, dir, func() time.Time { return time.Unix(100, 0) })
	db := processor(t, dir)
	_, err := s.Outbox.DeliverAny(t.Context(), func(ctx context.Context, d delivery) error {
		if d != wantDelivery(1, 0, order.ActionCharge()) {
			t.Fatalf("original charge = %+v", d)
		}
		if err := accept(ctx, db, d); err != nil {
			return err
		}
		os.Exit(crashAfterCharge)
		return nil
	})
	t.Fatalf("worker returned before crash: %v", err)
}

func TestChargeRetriesBeforeRefund(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	now := time.Unix(100, 0)
	s := openOrder(t, dir, func() time.Time { return now })
	if err := s.Create(ctx, "checkout", 4200); err != nil {
		t.Fatal(err)
	}
	for i, event := range []order.Event{order.EventPay(), order.EventCancel()} {
		if err := s.Apply(ctx, "checkout", int64(i), event); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCheckoutWorker$")
	cmd.Env = append(os.Environ(), "FSM_ORDER_CRASH_DIR="+dir)
	output, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != crashAfterCharge {
		t.Fatalf("worker exit = %v\n%s", err, output)
	}
	s = openOrder(t, dir, func() time.Time { return now })
	if ok, err := s.Outbox.DeliverAny(ctx, func(context.Context, delivery) error { t.Fatal("bypassed the original charge lease"); return nil }); ok || !errors.Is(err, sqliteoutbox.ErrDeliveryInFlight) {
		t.Fatalf("after restart = %v, %v", ok, err)
	}
	now = now.Add(time.Minute)
	db := processor(t, dir)
	for _, want := range []delivery{wantDelivery(1, 0, order.ActionCharge()), wantDelivery(2, 0, order.ActionRefund())} {
		ok, err := s.Outbox.DeliverAny(ctx, func(ctx context.Context, got delivery) error {
			if got != want {
				t.Fatalf("delivery = %+v, want %+v", got, want)
			}
			return accept(ctx, db, got)
		})
		if !ok || err != nil {
			t.Fatalf("deliver = %v, %v", ok, err)
		}
	}
	if ok, err := s.Outbox.DeliverAny(ctx, func(context.Context, delivery) error { t.Fatal("unexpected extra delivery"); return nil }); ok || err != nil {
		t.Fatalf("drained queue = %v, %v", ok, err)
	}
	var charges, refunds, total int
	err = db.QueryRow(`SELECT count(*) FILTER (WHERE kind=? AND cents=4200 AND attempts=2),
   count(*) FILTER (WHERE kind=? AND cents=4200 AND attempts=1), count(*) FROM receipts`,
		order.ActionCharge().String(), order.ActionRefund().String()).Scan(&charges, &refunds, &total)
	if err != nil || charges != 1 || refunds != 1 || total != 2 {
		t.Fatalf("processor charges=%d refunds=%d total=%d err=%v", charges, refunds, total, err)
	}
}
