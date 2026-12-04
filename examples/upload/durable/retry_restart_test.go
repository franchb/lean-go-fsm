package durable_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func requireDeferred(t *testing.T, ok bool, err error, deadline time.Time) {
	t.Helper()
	var deferred *durable.DeliveryDeferredError
	if ok || !errors.As(err, &deferred) || !deferred.RetryAt.Equal(deadline) {
		t.Fatalf("delivery = %v, %v; want deferral until %v", ok, err, deadline)
	}
}

func beginPart(t *testing.T, s *durable.Store, id string, part uint32) {
	t.Helper()
	if err := s.Create(t.Context(), id); err != nil {
		t.Fatal(err)
	}
	if err := s.Apply(t.Context(), id, 0, m.InputBegin(part)); err != nil {
		t.Fatal(err)
	}
}

func queueUploadPair(t *testing.T, s *durable.Store) {
	t.Helper()
	beginPart(t, s, "A", 42)
	if err := s.Apply(t.Context(), "A", 1, m.InputSent(7)); err != nil {
		t.Fatal(err)
	}
	beginPart(t, s, "B", 23)
}

func TestRetryAfterAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(100, 999999999)
	opts := durable.Options{Now: func() time.Time { return now }}
	writer := workerStoreWithOptions(t, dir, opts)
	ctx := t.Context()
	queueUploadPair(t, writer)

	var original durable.Delivery
	ok, err := writer.DeliverNext(ctx, "A", func(_ context.Context, d durable.Delivery) error {
		original = d
		now = now.Add(5 * time.Second) // Time spent in the handler.
		return fmt.Errorf("destination throttled: %w", durable.RetryAfter(30*time.Second))
	})
	deadline := now.Add(30 * time.Second)
	requireDeferred(t, ok, err, deadline)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	fresh := workerStoreWithOptions(t, dir, opts)
	var got durable.Delivery
	record := func(_ context.Context, d durable.Delivery) error { got = d; return nil }
	ok, err = fresh.DeliverAny(ctx, record)
	wantB := durable.Delivery{ID: durable.ActionID{UploadID: "B", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 23}}
	if !ok || err != nil || got != wantB {
		t.Fatalf("first delivery after restart = %+v, %v, %v", got, ok, err)
	}

	noCall := func(context.Context, durable.Delivery) error { t.Fatal("handler invoked before deadline"); return nil }
	now = deadline.Add(-time.Nanosecond)
	ok, err = fresh.DeliverNext(ctx, "A", noCall)
	requireDeferred(t, ok, err, deadline)
	ok, err = fresh.DeliverAny(ctx, noCall)
	requireDeferred(t, ok, err, deadline)

	now = deadline
	ok, err = fresh.DeliverAny(ctx, record)
	wantA1 := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 42}}
	if !ok || err != nil || got != original || got != wantA1 {
		t.Fatalf("retry = %+v, %v, %v; original %+v", got, ok, err, original)
	}
	wantA2 := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 2}, Kind: "ArmTimer", Data: m.Data{Part: 42, Attempt: 7}}
	if d := nextDelivery(t, fresh, "A"); d != wantA2 {
		t.Fatalf("after retry got %+v, want %+v", d, wantA2)
	}
	if ok, err := fresh.DeliverAny(ctx, noCall); ok || err != nil {
		t.Fatalf("drained = %v, %v", ok, err)
	}
}

func TestStaleRetryAfterCannotPostponeReplacement(t *testing.T) {
	dir := t.TempDir()
	now := time.Unix(123, 567)
	opts := durable.Options{Now: func() time.Time { return now }, DeliveryLease: time.Minute}
	old := workerStoreWithOptions(t, dir, opts)
	fresh := workerStoreWithOptions(t, dir, opts)
	beginPart(t, old, "A", 42)
	ctx := t.Context()
	const replacementDelay = 3 * time.Second
	var original durable.Delivery
	ok, err := old.DeliverNext(ctx, "A", func(_ context.Context, d durable.Delivery) error {
		original = d
		now = now.Add(opts.DeliveryLease)
		ok, err := fresh.DeliverAny(ctx, func(_ context.Context, reclaimed durable.Delivery) error {
			if reclaimed != original {
				t.Fatalf("replacement claimed %+v, want %+v", reclaimed, original)
			}
			return durable.RetryAfter(replacementDelay)
		})
		requireDeferred(t, ok, err, now.Add(replacementDelay))
		return durable.RetryAfter(time.Hour)
	})
	var deferred *durable.DeliveryDeferredError
	if ok || !errors.Is(err, durable.ErrStaleClaim) || errors.As(err, &deferred) {
		t.Fatalf("stale deferral = %v, %v", ok, err)
	}
	deadline := now.Add(replacementDelay)
	ok, err = fresh.DeliverAny(ctx, func(context.Context, durable.Delivery) error { t.Fatal("replacement delay lost"); return nil })
	requireDeferred(t, ok, err, deadline)
	now = deadline
	if d := nextDelivery(t, fresh, "A"); d != original {
		t.Fatalf("retry at replacement deadline = %+v, want %+v", d, original)
	}
}

func TestDeliverAnyBlockedByLeasesAndRetries(t *testing.T) {
	now := time.Unix(999, 3)
	s := workerStoreWithOptions(t, t.TempDir(), durable.Options{Now: func() time.Time { return now }})
	beginPart(t, s, "A", 1)
	beginPart(t, s, "B", 2)
	ctx := t.Context()
	noCall := func(context.Context, durable.Delivery) error { t.Fatal("blocked handler invoked"); return nil }
	ok, err := s.DeliverNext(ctx, "A", func(context.Context, durable.Delivery) error { return durable.RetryAfter(time.Hour) })
	requireDeferred(t, ok, err, now.Add(time.Hour))
	ok, err = s.DeliverNext(ctx, "B", func(context.Context, durable.Delivery) error {
		if ok, err := s.DeliverAny(ctx, noCall); ok || !errors.Is(err, durable.ErrDeliveryInFlight) {
			t.Fatalf("mixed deferred and live heads = %v, %v", ok, err)
		}
		return durable.RetryAfter(time.Second)
	})
	requireDeferred(t, ok, err, now.Add(time.Second))
	ok, err = s.DeliverAny(ctx, noCall)
	requireDeferred(t, ok, err, now.Add(time.Second))
	ok, err = s.DeliverNext(ctx, "A", noCall)
	requireDeferred(t, ok, err, now.Add(time.Hour))
}
