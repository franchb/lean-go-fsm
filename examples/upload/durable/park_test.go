package durable

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRequeueMatchesCurrentPark(t *testing.T) {
	ctx := t.Context()
	s := openStore(t, filepath.Join(t.TempDir(), "queue.db"))
	waiting(t, s)
	park := func() ParkedDelivery {
		t.Helper()
		ok, err := s.DeliverAny(ctx, func(context.Context, Delivery) error { return Park("repair endpoint") })
		if ok || !errors.Is(err, ErrDeliveryParked) {
			t.Fatalf("park = %v, %v", ok, err)
		}
		rows, err := s.ListParked(ctx)
		if err != nil || len(rows) != 1 {
			t.Fatalf("inspection = %+v, %v", rows, err)
		}
		return rows[0]
	}
	a := park()
	wrong := a.ID
	wrong.Index++
	if err := s.Requeue(ctx, wrong, a.ParkID); !errors.Is(err, ErrStalePark) {
		t.Fatalf("wrong action = %v", err)
	}
	if err := s.Requeue(ctx, a.ID, a.ParkID); err != nil {
		t.Fatal(err)
	}
	b := park()
	if a.ID != b.ID || a.ParkID == b.ParkID {
		t.Fatalf("first park %+v, second %+v", a, b)
	}
	if err := s.Requeue(ctx, a.ID, a.ParkID); !errors.Is(err, ErrStalePark) {
		t.Fatalf("old inspection released a new park: %v", err)
	}
	if err := s.Requeue(ctx, b.ID, b.ParkID); err != nil {
		t.Fatal(err)
	}
	if err := s.Requeue(ctx, b.ID, b.ParkID); !errors.Is(err, ErrStalePark) {
		t.Fatalf("duplicate requeue = %v", err)
	}
}

func TestParkFailureLeavesOriginalLease(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(100, 123)
	s := openAt(t, filepath.Join(t.TempDir(), "queue.db"), &now)
	waiting(t, s)
	if _, err := s.db.Exec(`CREATE TRIGGER fail_park BEFORE UPDATE OF park_reason ON delivery_claims
		BEGIN SELECT RAISE(ABORT, 'park failed'); END`); err != nil {
		t.Fatal(err)
	}
	ok, err := s.DeliverNext(ctx, "upload", func(context.Context, Delivery) error { return Park("repair") })
	if ok || err == nil || errors.Is(err, ErrDeliveryParked) {
		t.Fatalf("failed park = %v, %v", ok, err)
	}
	if rows, err := s.ListParked(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("after rollback = %+v, %v", rows, err)
	}
	noCall := func(context.Context, Delivery) error { t.Fatal("lost original lease"); return nil }
	if ok, err := s.DeliverAny(ctx, noCall); ok || !errors.Is(err, ErrDeliveryInFlight) {
		t.Fatalf("rolled back claim = %v, %v", ok, err)
	}
}
