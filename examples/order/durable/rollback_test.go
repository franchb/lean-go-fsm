package durable_test

import (
	"context"
	"strings"
	"testing"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
)

func TestFailedSecondEffectRollsBackTransition(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	s := openOrder(t, dir, nil)
	if err := s.Create(ctx, "checkout", 4200); err != nil {
		t.Fatal(err)
	}
	for i, event := range []order.Event{order.EventPay(), order.EventShip()} {
		if err := s.Apply(ctx, "checkout", int64(i), event); err != nil {
			t.Fatal(err)
		}
	}
	// Deliver emits Confirm followed by CloseOrder. Fail after the snapshot
	// update and the first successful outbox insert in that transaction.
	_, err := s.Outbox.DB().Exec(`CREATE TRIGGER reject_second BEFORE INSERT ON outbox
  WHEN NEW.version=3 AND NEW.action_index=1 BEGIN SELECT RAISE(ABORT,'reject second effect'); END`)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, "checkout", 2, order.EventDeliver()); err == nil || !strings.Contains(err.Error(), "reject second effect") {
		t.Fatalf("injected second insert failure = %v", err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openOrder(t, dir, nil)
	snap, err := s.Load(ctx, "checkout")
	if err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := s.Outbox.DB().QueryRow("SELECT count(*) FROM outbox WHERE version=3").Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if snap.Version != 2 || snap.State != order.StateShipped() || pending != 0 {
		t.Fatalf("after rollback snapshot=%+v new effects=%d", snap, pending)
	}
	if _, err := s.Outbox.DB().Exec("DROP TRIGGER reject_second"); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, "checkout", 2, order.EventDeliver()); err != nil {
		t.Fatal(err)
	}
	for _, want := range []delivery{wantDelivery(1, 0, order.ActionCharge()), wantDelivery(2, 0, order.ActionDispatch()), wantDelivery(3, 0, order.ActionConfirm()), wantDelivery(3, 1, order.ActionCloseOrder())} {
		ok, err := s.Outbox.DeliverNext(ctx, "checkout", func(_ context.Context, got delivery) error {
			if got != want {
				t.Fatalf("delivery after retry = %+v, want %+v", got, want)
			}
			return nil
		})
		if !ok || err != nil {
			t.Fatalf("deliver = %v, %v", ok, err)
		}
	}
}
