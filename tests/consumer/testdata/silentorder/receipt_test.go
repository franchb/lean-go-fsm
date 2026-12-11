package orders_test

import (
	"path/filepath"
	"testing"

	"example.org/orders/durable"
	order "example.org/orders/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// verify-initial generates a variant with an explicit silent Created/Ship self-loop.
func TestSilentCommandReceipt(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "orders.db")
	s, err := durable.Open(path, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if err := s.Create(ctx, "order", 199); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id      string
		event   order.Event
		outcome sqliteoutbox.CommandOutcome
	}{
		{"silent", order.EventShip(), sqliteoutbox.OutcomeAccepted},
		{"refused", order.EventDeliver(), sqliteoutbox.OutcomeRefused},
	} {
		if _, err := s.Admit(ctx, "order", tc.id, tc.event); err != nil {
			t.Fatal(err)
		}
		r, ok, err := s.ConsumeNext(ctx, "order")
		if err != nil || !ok || r.Outcome != tc.outcome {
			t.Fatal(r, ok, err)
		}
	}
	if snap, err := s.Load(ctx, "order"); err != nil || snap.State != order.StateCreated() || snap.Version != 2 {
		t.Fatal(snap, err)
	}
	var count int
	if err := s.Outbox.DB().QueryRow("SELECT count(*) FROM outbox").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := durable.Open(path, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	got, found, err := reopened.LookupCommand(ctx, "order", "silent")
	if err != nil || !found || got.Outcome != sqliteoutbox.OutcomeAccepted || got.Version != 1 {
		t.Fatal(got, found, err)
	}
	if retry, err := reopened.Admit(ctx, "order", "silent", order.EventShip()); err != nil || retry != got {
		t.Fatal(retry, err)
	}
}
