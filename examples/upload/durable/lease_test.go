package durable_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// Two workers share one database. The first callback stays blocked until the
// second has both completed B's work and reclaimed the same action for A.
func TestLeasedDeliveryAcrossUploads(t *testing.T) {
	dir := t.TempDir()
	const lease = time.Minute
	var clock atomic.Int64
	clock.Store(time.Unix(100, 999999999).UnixNano())
	opts := durable.Options{DeliveryLease: lease, Now: func() time.Time { return time.Unix(0, clock.Load()) }}
	first, second := workerStoreWithOptions(t, dir, opts), workerStoreWithOptions(t, dir, opts)
	ctx := t.Context()

	for _, id := range []string{"A", "B"} {
		if err := first.Create(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	for i, input := range []m.Input{m.InputBegin(42), m.InputSent(7), m.InputAck(42, 7)} {
		if err := first.Apply(ctx, "A", int64(i), input); err != nil {
			t.Fatal(err)
		}
	}
	original, resume := holdDelivery(t, first, "A", nil)
	if original.ID != (durable.ActionID{UploadID: "A", Version: 1, Index: 0}) || original.Kind != "SendPart" || original.Data != (m.Data{Part: 42}) {
		t.Fatalf("first delivery = %+v", original)
	}

	if version, err := second.ApplyOnce(ctx, "B", "begin-B", 0, m.InputBegin(23)); err != nil || version != 1 {
		t.Fatalf("B submission = %d, %v", version, err)
	}
	b := nextDelivery(t, second, "B")
	if b.ID != (durable.ActionID{UploadID: "B", Version: 1, Index: 0}) || b.Kind != "SendPart" || b.Data != (m.Data{Part: 23}) {
		t.Fatalf("B delivery = %+v", b)
	}
	clock.Add(int64(lease - time.Nanosecond))
	requireInFlight(t, second, "A")
	clock.Add(1)
	ok, err := second.DeliverNext(ctx, "A", func(_ context.Context, reclaimed durable.Delivery) error {
		if reclaimed != original {
			t.Fatalf("reclaimed %+v, want %+v", reclaimed, original)
		}
		if ok, err := resume(); ok || !errors.Is(err, durable.ErrStaleClaim) {
			t.Fatalf("stale ack = %v, %v", ok, err)
		}
		// A late acknowledgement must leave the replacement's claim and FIFO head intact.
		requireInFlight(t, first, "A")
		return nil
	})
	if !ok || err != nil {
		t.Fatalf("replacement ack = %v, %v", ok, err)
	}
	for _, want := range []struct {
		version int64
		index   int
		kind    string
	}{{2, 0, "ArmTimer"}, {3, 0, "CancelTimer"}, {3, 1, "Commit"}} {
		d := nextDelivery(t, first, "A")
		id := durable.ActionID{UploadID: "A", Version: want.version, Index: want.index}
		if d.ID != id || d.Kind != want.kind {
			t.Fatalf("next = %+v, want %+v %s", d, id, want.kind)
		}
	}
	if ok, err := second.DeliverNext(ctx, "A", func(context.Context, durable.Delivery) error { t.Fatal("redelivered acknowledged action"); return nil }); ok || err != nil {
		t.Fatalf("drained A = %v, %v", ok, err)
	}
}

// holdDelivery returns once the handler starts. Calling resume lets it return
// its supplied result and waits for DeliverNext to finish.
func holdDelivery(t *testing.T, s *durable.Store, id string, handlerResult error) (durable.Delivery, func() (bool, error)) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	var workers sync.WaitGroup
	t.Cleanup(func() { cancel(); workers.Wait() })
	started := make(chan durable.Delivery, 1)
	resume := make(chan struct{})
	type outcome struct {
		acknowledged bool
		err          error
	}
	finished := make(chan outcome, 1)
	workers.Go(func() {
		ok, err := s.DeliverNext(ctx, id, func(ctx context.Context, d durable.Delivery) error {
			started <- d
			select {
			case <-resume:
				return handlerResult
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		finished <- outcome{ok, err}
	})
	var original durable.Delivery
	select {
	case original = <-started:
	case result := <-finished:
		t.Fatalf("%s returned before dispatch: %+v", id, result)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	return original, func() (bool, error) {
		close(resume)
		select {
		case result := <-finished:
			return result.acknowledged, result.err
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
}

func requireInFlight(t *testing.T, s *durable.Store, id string) {
	t.Helper()
	called := false
	ok, err := s.DeliverNext(t.Context(), id, func(context.Context, durable.Delivery) error {
		called = true
		return nil
	})
	if called || ok || !errors.Is(err, durable.ErrDeliveryInFlight) {
		t.Fatalf("leased head for %s: handler called=%v, acknowledged=%v, error=%v", id, called, ok, err)
	}
}

func nextDelivery(t *testing.T, s *durable.Store, id string) durable.Delivery {
	t.Helper()
	var got durable.Delivery
	ok, err := s.DeliverNext(t.Context(), id, func(_ context.Context, d durable.Delivery) error { got = d; return nil })
	if !ok || err != nil {
		t.Fatalf("DeliverNext(%s) = %v, %v", id, ok, err)
	}
	return got
}
