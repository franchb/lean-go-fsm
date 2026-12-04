package durable

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRetryAfterRequiresCurrentLease(t *testing.T) {
	now := time.Unix(100, 321)
	s := openAt(t, filepath.Join(t.TempDir(), "queue.db"), &now)
	waiting(t, s)
	ok, err := s.DeliverNext(t.Context(), "upload", func(context.Context, Delivery) error {
		now = now.Add(time.Minute)
		return RetryAfter(time.Hour)
	})
	if ok || !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("deferral at lease expiry = %v, %v", ok, err)
	}
	if ok, err := s.DeliverAny(t.Context(), func(context.Context, Delivery) error { return nil }); !ok || err != nil {
		t.Fatalf("reclaim at expiry = %v, %v", ok, err)
	}
}

func TestRetryAfterCommitFailureLeavesLease(t *testing.T) {
	now := time.Unix(100, 321)
	s := openAt(t, filepath.Join(t.TempDir(), "queue.db"), &now)
	waiting(t, s)
	_, err := s.db.Exec(`CREATE TRIGGER fail_delay BEFORE UPDATE OF token ON delivery_claims
		WHEN NEW.token = X'' BEGIN SELECT RAISE(ABORT, 'delay failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	ok, err := s.DeliverAny(t.Context(), func(context.Context, Delivery) error { return RetryAfter(time.Hour) })
	var deferred *DeliveryDeferredError
	if ok || err == nil || errors.As(err, &deferred) || errors.Is(err, ErrStaleClaim) {
		t.Fatalf("failed reservation = %v, %v", ok, err)
	}
	if ok, err := s.DeliverNext(t.Context(), "upload", func(context.Context, Delivery) error {
		t.Fatal("failed reservation released the live lease")
		return nil
	}); ok || !errors.Is(err, ErrDeliveryInFlight) {
		t.Fatalf("original lease = %v, %v", ok, err)
	}
	now = now.Add(time.Minute)
	for _, delay := range []time.Duration{0, -time.Second} {
		request := RetryAfter(delay)
		ok, err := s.DeliverAny(t.Context(), func(context.Context, Delivery) error { return request })
		if ok || !errors.Is(err, request) {
			t.Fatalf("immediate retry %s = %v, %v", delay, ok, err)
		}
	}
	if ok, err := s.DeliverAny(t.Context(), func(context.Context, Delivery) error { return nil }); !ok || err != nil {
		t.Fatalf("retry after immediate release = %v, %v", ok, err)
	}
}
