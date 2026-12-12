package consumer_test

import (
	"context"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/order/durable"
	m "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

func TestOrderJournal(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "orders.db")
	s := openOrderFile(t, path)
	if err := s.Create(ctx, "a", 500); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(ctx, "a", 0, m.EventShip()); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if _, err := s.ApplyOnce(ctx, "a", "pay", 1, m.EventPay()); err != nil {
			t.Fatal(err)
		}
	}
	for i, e := range []m.Event{m.EventShip(), m.EventDeliver()} {
		if _, err := s.Admit(ctx, "a", e.String(), e); err != nil {
			t.Fatal(err)
		}
		r, ok, err := s.ConsumeNext(ctx, "a")
		if err != nil || !ok || r.Sequence != int64(i+1) || r.Version != int64(i+3) {
			t.Fatal(r, err)
		}
	}
	before, err := s.Replay(ctx, "a")
	if err != nil || before.From != 0 || before.Snapshot.State != m.StateDelivered() || before.Snapshot.Version != 4 {
		t.Fatal(before, err)
	}
	var delivered []durable.Intent
	handle := func(_ context.Context, d sqliteoutbox.Delivery[durable.Amount]) error {
		for _, a := range []m.Action{m.ActionCharge(), m.ActionDispatch(), m.ActionConfirm(), m.ActionCloseOrder()} {
			if a.String() == d.Kind {
				delivered = append(delivered, durable.Intent{ID: d.ID, Action: a, Amount: d.Data})
				return nil
			}
		}
		t.Fatalf("unexpected action %q", d.Kind)
		return nil
	}
	if ok, err := s.Outbox.DeliverNext(ctx, "a", handle); err != nil || !ok {
		t.Fatal(err)
	}
	if _, err := s.Outbox.DB().Exec("UPDATE orders SET snapshot=x''"); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	s = openOrderFile(t, path)
	if _, err := s.Load(ctx, "a"); err == nil {
		t.Fatal("damaged snapshot loaded")
	}
	after, err := s.Recover(ctx, "a")
	if err != nil || after.Snapshot.Schema != 2 || !reflect.DeepEqual(before.Effects, after.Effects) {
		t.Fatal(after, err)
	}
	if got, err := s.Load(ctx, "a"); err != nil || got != after.Snapshot {
		t.Fatal(got, err)
	}
	if v, err := s.ApplyOnce(ctx, "a", "pay", 0, m.EventPay()); err != nil || v != 2 {
		t.Fatal(v, err)
	}
	for {
		ok, err := s.Outbox.DeliverNext(ctx, "a", handle)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
	}
	if len(delivered) != 4 || !reflect.DeepEqual(delivered, after.Effects) {
		t.Fatal(delivered, after.Effects)
	}
	for _, bad := range []string{"UPDATE order_events SET schema=3 WHERE version=1", "UPDATE order_events SET schema=1; DELETE FROM order_events WHERE version=2"} {
		if _, err := s.Outbox.DB().Exec(bad); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Recover(ctx, "a"); err == nil {
			t.Fatal("accepted corrupt journal")
		}
		if got, err := s.Load(ctx, "a"); err != nil || got != after.Snapshot {
			t.Fatal(got, err)
		}
	}
}
