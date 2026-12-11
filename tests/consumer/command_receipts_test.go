package consumer_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	deploystore "github.com/franchb/lean-go-fsm/examples/deploy/durable"
	deploy "github.com/franchb/lean-go-fsm/examples/deploy/machine"
	orderstore "github.com/franchb/lean-go-fsm/examples/order/durable"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

func checkIntentCount(t *testing.T, db *sql.DB, instance string, version int64, want int) {
	t.Helper()
	var got int
	err := db.QueryRowContext(t.Context(), "SELECT count(*) FROM outbox WHERE upload_id=? AND version=?", instance, version).Scan(&got)
	if err != nil || got != want {
		t.Fatalf("%s version %d has %d persisted intents, want %d: %v", instance, version, got, want, err)
	}
}

func TestCommandReceiptConcurrentOrders(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "orders.db")
	open := func() *orderstore.Store {
		s, err := orderstore.Open(path, sqliteoutbox.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	a, b := open(), open()
	for _, id := range []string{"first", "second"} {
		if err := a.Create(ctx, id, 4200); err != nil {
			t.Fatal(err)
		}
	}

	type result struct {
		version int64
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, worker := range []*orderstore.Store{a, b} {
		go func() {
			<-start
			version, err := worker.ApplyOnce(ctx, "first", "pay", 0, order.EventPay())
			results <- result{version, err}
		}()
	}
	close(start)
	for range 2 {
		r := <-results
		if r.err != nil || r.version != 1 {
			t.Fatalf("concurrent payment returned %d, %v", r.version, r.err)
		}
	}
	snap, err := a.Load(ctx, "first")
	if err != nil || snap.Version != 1 || snap.State != order.StatePaid() {
		t.Fatalf("after payment: %+v, %v", snap, err)
	}
	checkIntentCount(t, a.Outbox.DB(), "first", 1, 1)
	if v, err := b.ApplyOnce(ctx, "second", "pay", 0, order.EventCancel()); err != nil || v != 1 {
		t.Fatalf("reused ID on independent order: %d, %v", v, err)
	}
	checkIntentCount(t, b.Outbox.DB(), "second", 1, 1)
	if v, err := a.ApplyOnce(ctx, "first", "ship", 1, order.EventShip()); err != nil || v != 2 {
		t.Fatalf("ship: %d, %v", v, err)
	}
	if v, err := b.ApplyOnce(ctx, "first", "pay", 0, order.EventPay()); err != nil || v != 1 {
		t.Fatalf("retry after shipment: %d, %v", v, err)
	}

	// A single persisted charge can reach the processor twice if its response is lost.
	lost := errors.New("lost processor response")
	var calls int
	charge := func(_ context.Context, item sqliteoutbox.Delivery[orderstore.Amount]) error {
		calls++
		if item.ID != (sqliteoutbox.ActionID{InstanceID: "first", Version: 1, Index: 0}) ||
			item.Kind != order.ActionCharge().String() || item.Data.Cents != 4200 {
			t.Fatalf("charge attempt %d: %+v", calls, item)
		}
		if calls == 1 {
			return lost
		}
		return nil
	}
	if ok, err := a.Outbox.DeliverNext(ctx, "first", charge); ok || !errors.Is(err, lost) {
		t.Fatalf("lost delivery acknowledgement: %t, %v", ok, err)
	}
	checkIntentCount(t, a.Outbox.DB(), "first", 1, 1)
	if ok, err := b.Outbox.DeliverNext(ctx, "first", charge); !ok || err != nil || calls != 2 {
		t.Fatalf("retried delivery: %t, %v (%d calls)", ok, err, calls)
	}
	checkIntentCount(t, a.Outbox.DB(), "first", 1, 0)
}

func TestCommandReceiptDeploymentLostReply(t *testing.T) {
	const workerDB = "LEAN_GO_FSM_COMMAND_RECEIPT_WORKER_DB"
	const terminated = 86
	ctx := t.Context()
	open := func(path string) *deploystore.Store {
		s, err := deploystore.Open(path, sqliteoutbox.Options{})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	}
	if path := os.Getenv(workerDB); path != "" {
		s := open(path)
		if v, err := s.ApplyOnce(ctx, "release", "decide", 1, deploy.InputApprove(1)); err != nil || v != 2 {
			t.Fatalf("approve: %d, %v", v, err)
		}
		os.Exit(terminated) // Stop after the commit, before writing any reply.
	}

	path := filepath.Join(t.TempDir(), "deploy.db")
	s := open(path)
	if err := s.Create(ctx, "release"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.ApplyOnce(ctx, "release", "promote", 0, deploy.InputPromote()); err != nil || v != 1 {
		t.Fatalf("promote: %d, %v", v, err)
	}
	if _, err := s.Outbox.DB().Exec(`CREATE TRIGGER fail_decision BEFORE INSERT ON command_receipts
		WHEN NEW.command_id='decide' BEGIN SELECT RAISE(ABORT,'failed receipt'); END`); err != nil {
		t.Fatal(err)
	}
	if v, err := s.ApplyOnce(ctx, "release", "decide", 1, deploy.InputCancel(1)); err == nil || !strings.Contains(err.Error(), "failed receipt") || v != 0 {
		t.Fatalf("injected receipt failure: %d, %v", v, err)
	}
	snap, err := s.Load(ctx, "release")
	if err != nil || snap.Version != 1 || snap.Session.State != deploy.StateStaged() || !snap.Session.Data.Pending {
		t.Fatalf("failed save changed pending deployment: %+v, %v", snap, err)
	}
	checkIntentCount(t, s.Outbox.DB(), "release", 2, 0)
	if _, err := s.Outbox.DB().Exec("DROP TRIGGER fail_decision"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestCommandReceiptDeploymentLostReply$")
	child.Env = append(os.Environ(), workerDB+"="+path)
	out, err := child.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != terminated || len(out) != 0 {
		t.Fatalf("worker termination before reply: %v, output %q", err, out)
	}

	s = open(path)
	snap, err = s.Load(ctx, "release")
	if err != nil || snap.Version != 2 || snap.Session.State != deploy.StateLive() || snap.Session.Data.Pending {
		t.Fatalf("after restart: %+v, %v", snap, err)
	}
	checkIntentCount(t, s.Outbox.DB(), "release", 2, 1)
	if v, err := s.ApplyOnce(ctx, "release", "rollback", 2, deploy.InputRollback()); err != nil || v != 3 {
		t.Fatalf("later command: %d, %v", v, err)
	}
	if v, err := s.ApplyOnce(ctx, "release", "decide", 1, deploy.InputApprove(1)); err != nil || v != 2 {
		t.Fatalf("retry must recover original approval: %d, %v", v, err)
	}
	if _, err := s.ApplyOnce(ctx, "release", "decide", 3, deploy.InputApprove(2)); !errors.Is(err, sqliteoutbox.ErrCommandReuse) {
		t.Fatalf("same command ID with a different approval token: %v", err)
	}
	snap, err = s.Load(ctx, "release")
	if err != nil || snap.Version != 3 || snap.Session.State != deploy.StateStaged() || snap.Session.Data.Pending {
		t.Fatalf("retry changed deployment: %+v, %v", snap, err)
	}
	checkIntentCount(t, s.Outbox.DB(), "release", 2, 1)
	for index, kind := range []deploy.Action{deploy.ActionRequestApproval(), deploy.ActionRelease(), deploy.ActionRevert()} {
		ok, err := s.Outbox.DeliverNext(ctx, "release", func(_ context.Context, item sqliteoutbox.Delivery[uint64]) error {
			if item.ID.Version != int64(index+1) || item.ID.Index != 0 || item.Kind != kind.String() || item.Data != 1 {
				t.Fatalf("delivery %d: %+v", index, item)
			}
			return nil
		})
		if err != nil || !ok {
			t.Fatalf("delivery %d: %t, %v", index, ok, err)
		}
	}
}
