package durable_test

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestDeliverAnyAfterRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	const lease = time.Minute
	var clock atomic.Int64
	clock.Store(time.Unix(100, 999999999).UnixNano())
	opts := durable.Options{Now: func() time.Time { return time.Unix(0, clock.Load()) }, DeliveryLease: lease}
	writer := workerStoreWithOptions(t, dir, opts)
	for _, id := range []string{"A", "B"} {
		if err := writer.Create(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	for i, input := range []m.Input{m.InputBegin(42), m.InputSent(7)} {
		if err := writer.Apply(ctx, "A", int64(i), input); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Apply(ctx, "B", 0, m.InputBegin(23)); err != nil {
		t.Fatal(err)
	}
	a1, ackOriginal := holdDelivery(t, writer, "A", nil)
	wantA1 := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 42}}
	if a1 != wantA1 {
		t.Fatalf("first worker got %+v, want %+v", a1, wantA1)
	}

	// This worker opens the existing database after A1 was leased. It is
	// never given either upload ID to select its work.
	fresh := workerStoreWithOptions(t, dir, opts)
	var got durable.Delivery
	record := func(_ context.Context, d durable.Delivery) error { got = d; return nil }
	wantB1 := durable.Delivery{ID: durable.ActionID{UploadID: "B", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 23}}
	if ok, err := fresh.DeliverAny(ctx, record); !ok || err != nil || got != wantB1 {
		t.Fatalf("fresh worker discovered %+v, %v, %v; want %+v", got, ok, err, wantB1)
	}
	noCall := func(context.Context, durable.Delivery) error { t.Fatal("unexpected invocation of handler"); return nil }
	clock.Add(int64(lease - time.Nanosecond))
	if ok, err := fresh.DeliverAny(ctx, noCall); ok || !errors.Is(err, durable.ErrDeliveryInFlight) {
		t.Fatalf("one nanosecond before expiry = %v, %v", ok, err)
	}

	clock.Add(1)
	ok, err := fresh.DeliverAny(ctx, func(_ context.Context, d durable.Delivery) error {
		if d != a1 {
			t.Fatalf("reclaimed %+v, want original %+v", d, a1)
		}
		if ok, err := ackOriginal(); ok || !errors.Is(err, durable.ErrStaleClaim) {
			t.Fatalf("original acknowledgement = %v, %v", ok, err)
		}
		if ok, err := writer.DeliverAny(ctx, noCall); ok || !errors.Is(err, durable.ErrDeliveryInFlight) {
			t.Fatalf("while replacement owns A1 = %v, %v", ok, err)
		}
		return nil
	})
	if !ok || err != nil {
		t.Fatalf("replacement acknowledgement = %v, %v", ok, err)
	}

	wantA2 := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 2}, Kind: "ArmTimer", Data: m.Data{Part: 42, Attempt: 7}}
	if ok, err := fresh.DeliverAny(ctx, record); !ok || err != nil || got != wantA2 {
		t.Fatalf("next delivery = %+v, %v, %v; want %+v", got, ok, err, wantA2)
	}
	if ok, err := fresh.DeliverAny(ctx, noCall); ok || err != nil {
		t.Fatalf("drained outbox = %v, %v", ok, err)
	}
}
