package durable

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestRenewKeepsLaterDeadline(t *testing.T) {
	now := time.Unix(100, 800)
	s := openAt(t, filepath.Join(t.TempDir(), "queue.db"), &now)
	waiting(t, s)
	ok, err := s.DeliverNext(t.Context(), "upload", func(ctx context.Context, _ Delivery) error {
		// Cross a second with a smaller nanosecond component. Neither a
		// same-second nor a whole-second clock regression can shorten it.
		for _, tick := range []time.Time{time.Unix(145, 500), time.Unix(145, 200), time.Unix(144, 900)} {
			now = tick
			if err := Renew(ctx); err != nil {
				return err
			}
		}
		var sec, nsec int64
		if err := s.db.QueryRowContext(ctx, "SELECT expires_sec, expires_nsec FROM delivery_claims").Scan(&sec, &nsec); err != nil {
			return err
		}
		if sec != 205 || nsec != 500 {
			t.Fatalf("renewed deadline = (%d, %d), want (205, 500)", sec, nsec)
		}
		now = time.Unix(205, 499)
		return nil
	})
	if !ok || err != nil {
		t.Fatalf("acknowledgement before renewed deadline = %v, %v", ok, err)
	}
}

func TestRenewRequiresActiveHandlerContext(t *testing.T) {
	ctx := t.Context()
	if err := Renew(ctx); !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("outside handler = %v", err)
	}
	now := time.Unix(100, 50)
	s := openAt(t, filepath.Join(t.TempDir(), "queue.db"), &now)
	waiting(t, s)
	// A failed acknowledgement leaves a live database claim after the callback.
	if _, err := s.db.Exec(`CREATE TRIGGER fail_ack BEFORE DELETE ON outbox
		BEGIN SELECT RAISE(ABORT, 'ack failure'); END`); err != nil {
		t.Fatal(err)
	}
	var saved context.Context
	ok, err := s.DeliverAny(ctx, func(handlerCtx context.Context, _ Delivery) error {
		saved = context.WithoutCancel(handlerCtx)
		cancelled, cancel := context.WithCancel(handlerCtx)
		cancel()
		if err := Renew(cancelled); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled renewal = %v", err)
		}
		return nil
	})
	if saved == nil || ok || err == nil || errors.Is(err, ErrStaleClaim) {
		t.Fatalf("failed acknowledgement = %v, %v", ok, err)
	}
	if err := Renew(saved); !errors.Is(err, ErrStaleClaim) {
		t.Fatalf("saved context after callback = %v", err)
	}
}
