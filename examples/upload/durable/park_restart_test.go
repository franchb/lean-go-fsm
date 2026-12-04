package durable_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func inspectedPark(t *testing.T, s *durable.Store, action durable.Delivery, reason string) durable.ParkedDelivery {
	t.Helper()
	rows, err := s.ListParked(t.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("inspection = %+v, %v", rows, err)
	}
	p := rows[0]
	if p.ID != action.ID || p.Kind != action.Kind || p.Reason != reason || p.ParkID == "" {
		t.Fatalf("parked row = %+v; want %+v, reason %q", p, action, reason)
	}
	return p
}

func TestParkAcrossRestart(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	now := time.Unix(100, 999999999)
	opts := durable.Options{Now: func() time.Time { return now }}
	writer := workerStoreWithOptions(t, dir, opts)
	queueUploadPair(t, writer)
	const reason = "endpoint credential rejected"
	var original durable.Delivery
	ok, err := writer.DeliverNext(ctx, "A", func(_ context.Context, d durable.Delivery) error {
		original = d
		return fmt.Errorf("webhook failed: %w", durable.Park(reason))
	})
	if ok || !errors.Is(err, durable.ErrDeliveryParked) {
		t.Fatalf("park = %v, %v", ok, err)
	}
	before := inspectedPark(t, writer, original, reason)
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	now = now.Add(24 * time.Hour)
	fresh := workerStoreWithOptions(t, dir, opts)
	p := inspectedPark(t, fresh, original, reason)
	if p.ParkID != before.ParkID || string(p.Payload) != `[2,{"part":42,"attempt_id":0}]` {
		t.Fatalf("reopened park = %+v, payload %s", p, p.Payload)
	}
	var delivered []durable.Delivery
	record := func(_ context.Context, d durable.Delivery) error {
		delivered = append(delivered, d)
		return nil
	}
	wantB := durable.Delivery{ID: durable.ActionID{UploadID: "B", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 23}}
	if ok, err := fresh.DeliverAny(ctx, record); !ok || err != nil || !slices.Equal(delivered, []durable.Delivery{wantB}) {
		t.Fatalf("first after restart = %+v, %v, %v", delivered, ok, err)
	}
	noCall := func(context.Context, durable.Delivery) error { t.Fatal("parked queue reached a handler"); return nil }
	if ok, err := fresh.DeliverAny(ctx, noCall); ok || !errors.Is(err, durable.ErrDeliveryParked) {
		t.Fatalf("global parked result = %v, %v", ok, err)
	}
	if ok, err := fresh.DeliverNext(ctx, "A", noCall); ok || !errors.Is(err, durable.ErrDeliveryParked) {
		t.Fatalf("named parked result = %v, %v", ok, err)
	}
	if err := fresh.Requeue(ctx, p.ID, p.ParkID); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if ok, err := fresh.DeliverAny(ctx, record); !ok || err != nil {
			t.Fatalf("drain after requeue = %v, %v", ok, err)
		}
	}
	if ok, err := fresh.DeliverAny(ctx, noCall); ok || err != nil {
		t.Fatalf("empty outbox = %v, %v", ok, err)
	}
	wantA1 := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 1}, Kind: "SendPart", Data: m.Data{Part: 42}}
	wantA2 := durable.Delivery{ID: durable.ActionID{UploadID: "A", Version: 2}, Kind: "ArmTimer", Data: m.Data{Part: 42, Attempt: 7}}
	if original != wantA1 || !slices.Equal(delivered, []durable.Delivery{wantB, original, wantA2}) {
		t.Fatalf("deliveries = %+v, original = %+v", delivered, original)
	}
}

func TestStaleWorkerAfterRequeue(t *testing.T) {
	for _, tc := range []struct {
		name   string
		result error
	}{{"ack", nil}, {"repark", durable.Park("stale reason")}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			dir := t.TempDir()
			now := time.Unix(123, 7)
			opts := durable.Options{Now: func() time.Time { return now }, DeliveryLease: time.Minute}
			old := workerStoreWithOptions(t, dir, opts)
			fresh := workerStoreWithOptions(t, dir, opts)
			beginPart(t, old, "A", 42)
			original, finishOld := holdDelivery(t, old, "A", tc.result)
			now = now.Add(opts.DeliveryLease)
			ok, err := fresh.DeliverAny(ctx, func(context.Context, durable.Delivery) error { return durable.Park("needs repair") })
			if ok || !errors.Is(err, durable.ErrDeliveryParked) {
				t.Fatalf("replacement park = %v, %v", ok, err)
			}
			p := inspectedPark(t, fresh, original, "needs repair")
			if err := fresh.Requeue(ctx, p.ID, p.ParkID); err != nil {
				t.Fatal(err)
			}
			ok, err = fresh.DeliverNext(ctx, "A", func(_ context.Context, d durable.Delivery) error {
				if d != original {
					t.Fatalf("replacement got %+v, want %+v", d, original)
				}
				if ok, err := finishOld(); ok || !errors.Is(err, durable.ErrStaleClaim) || errors.Is(err, durable.ErrDeliveryParked) {
					t.Fatalf("stale %s = %v, %v", tc.name, ok, err)
				}
				requireInFlight(t, old, "A")
				return nil
			})
			if !ok || err != nil {
				t.Fatalf("current acknowledgement = %v, %v", ok, err)
			}
			if rows, err := fresh.ListParked(ctx); err != nil || len(rows) != 0 {
				t.Fatalf("after repair = %+v, %v", rows, err)
			}
		})
	}
}
