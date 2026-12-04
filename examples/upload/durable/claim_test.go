package durable

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestDeliveryLeaseAtExpiryAndAckRollback(t *testing.T) {
	ctx := t.Context()
	now := time.Unix(100, 123)
	s := openAt(t, filepath.Join(t.TempDir(), "upload.db"), &now)
	waiting(t, s)
	var first Delivery
	ok, err := s.DeliverNext(ctx, "upload", func(_ context.Context, d Delivery) error {
		first = d
		now = now.Add(time.Minute)
		return nil
	})
	if ok || !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("ack at lease expiry = %v, %v", ok, err)
	}

	if _, err := s.db.Exec("CREATE TRIGGER fail_ack BEFORE DELETE ON outbox BEGIN SELECT RAISE(ABORT, 'ack failure'); END;"); err != nil {
		t.Fatal(err)
	}
	same := func(_ context.Context, d Delivery) error {
		if d != first {
			t.Errorf("reclaimed %+v; want %+v", d, first)
		}
		return nil
	}
	if ok, err := s.DeliverNext(ctx, "upload", same); ok || err == nil || errors.Is(err, ErrStaleClaim) {
		t.Fatalf("injected ack failure = %v, %v", ok, err)
	}
	if _, err := s.db.Exec("DROP TRIGGER fail_ack"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.DeliverNext(ctx, "upload", func(context.Context, Delivery) error { t.Fatal("ack rollback released the claim"); return nil }); ok || !errors.Is(err, ErrDeliveryInFlight) {
		t.Fatalf("rolled-back claim = %v, %v", ok, err)
	}
	now = now.Add(time.Minute)
	if ok, err := s.DeliverNext(ctx, "upload", same); !ok || err != nil {
		t.Fatalf("retry after ack failure = %v, %v", ok, err)
	}
}
