package durable_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func renewalWorker(t *testing.T, dir string, now *time.Time) *durable.Store {
	t.Helper()
	return workerStoreWithOptions(t, dir, durable.Options{
		Now: func() time.Time { return *now }, DeliveryLease: time.Minute,
	})
}

// Both endings start with the same one-minute lease. A renews at 45s. A fresh
// worker opens the database at 60s, where the initial lease would have expired.
func renewAndDeliverB(t *testing.T, handlerCtx context.Context, dir string, now *time.Time) *durable.Store {
	t.Helper()
	*now = time.Unix(45, 0)
	child, cancel := context.WithCancel(handlerCtx)
	defer cancel()
	if err := durable.Renew(child); err != nil {
		t.Fatalf("renew at 45s: %v", err)
	}
	*now = time.Unix(60, 0)
	fresh := renewalWorker(t, dir, now)
	requireInFlight(t, fresh, "A")
	var b durable.Delivery
	ok, err := fresh.DeliverAny(t.Context(), func(_ context.Context, d durable.Delivery) error {
		b = d
		return nil
	})
	want := durable.Delivery{ID: durable.ActionID{UploadID: "B", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 23}}
	if !ok || err != nil || b != want {
		t.Fatalf("discovery at 60s = %+v, %v, %v; want %+v", b, ok, err, want)
	}
	return fresh
}

func requireA2(t *testing.T, s *durable.Store) {
	t.Helper()
	want := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 2}, Kind: "ArmTimer", Data: m.Data{Part: 42, Attempt: 7}}
	if got := nextDelivery(t, s, "A"); got != want {
		t.Fatalf("after A1 got %+v, want %+v", got, want)
	}
	if ok, err := s.DeliverAny(t.Context(), func(context.Context, durable.Delivery) error {
		t.Fatal("acknowledged delivery repeated")
		return nil
	}); ok || err != nil {
		t.Fatalf("drained outbox = %v, %v", ok, err)
	}
}

func TestRenewedDeliveryAckAt90(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(0, 0)
	first := renewalWorker(t, dir, &now)
	queueUploadPair(t, first)
	ok, err := first.DeliverNext(t.Context(), "A", func(ctx context.Context, d durable.Delivery) error {
		if d.ID != (durable.ActionID{UploadID: "A", Version: 1}) {
			t.Fatalf("first action = %+v", d)
		}
		fresh := renewAndDeliverB(t, ctx, dir, &now)
		now = time.Unix(90, 0)
		requireInFlight(t, fresh, "A")
		return nil
	})
	if !ok || err != nil {
		t.Fatalf("original acknowledgement at 90s = %v, %v", ok, err)
	}
	requireA2(t, first)
}

func TestRenewedDeliveryReclaimAt105(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(0, 0)
	first := renewalWorker(t, dir, &now)
	queueUploadPair(t, first)
	var finishReplacement func() (bool, error)
	ok, err := first.DeliverAny(t.Context(), func(ctx context.Context, original durable.Delivery) error {
		want := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 42}}
		if original != want {
			t.Fatalf("first action = %+v, want %+v", original, want)
		}
		fresh := renewAndDeliverB(t, ctx, dir, &now)
		now = time.Unix(105, -1)
		requireInFlight(t, fresh, "A")
		now = time.Unix(105, 0)
		if err := durable.Renew(ctx); !errors.Is(err, durable.ErrStaleClaim) {
			t.Fatalf("renew at exact expiry = %v", err)
		}
		reclaimed, finish := holdDelivery(t, fresh, "A", nil)
		finishReplacement = finish
		if reclaimed != original {
			t.Fatalf("reclaimed %+v, want original %+v", reclaimed, original)
		}
		if err := durable.Renew(ctx); !errors.Is(err, durable.ErrStaleClaim) {
			t.Fatalf("renew against live replacement = %v", err)
		}
		return nil
	})
	if ok || !errors.Is(err, durable.ErrStaleClaim) {
		t.Fatalf("stale acknowledgement = %v, %v", ok, err)
	}
	requireInFlight(t, first, "A")
	if ok, err := finishReplacement(); !ok || err != nil {
		t.Fatalf("replacement acknowledgement = %v, %v", ok, err)
	}
	requireA2(t, first)
}
