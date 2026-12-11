package upgrade_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// These two tests are compiled against different releases.
func TestParkBeforeUpgrade(t *testing.T) {
	s := open(t)
	ok, err := s.DeliverAny(t.Context(), func(_ context.Context, d durable.Delivery) error {
		if d.ID != (durable.ActionID{UploadID: uploadID, Version: 5, Index: 0}) || d.Kind != "CancelTimer" {
			t.Fatalf("alpha.21 delivery = %+v", d)
		}
		return durable.Park("repair timer")
	})
	if ok || !errors.Is(err, durable.ErrDeliveryParked) {
		t.Fatalf("park = %v, %v", ok, err)
	}
	rows, err := s.ListParked(t.Context())
	if err != nil || len(rows) != 1 {
		t.Fatalf("parked = %+v, %v", rows, err)
	}
	if err := os.WriteFile("park-id", []byte(rows[0].ParkID), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestRequeueAfterUpgrade(t *testing.T) {
	s := open(t)
	parkID, err := os.ReadFile("park-id")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := s.DeliverAny(t.Context(), func(context.Context, durable.Delivery) error {
		t.Fatal("parked head or its successor was delivered")
		return nil
	})
	if ok || !errors.Is(err, durable.ErrDeliveryParked) {
		t.Fatalf("park after upgrade = %v, %v", ok, err)
	}
	if err := s.Requeue(t.Context(), durable.ActionID{UploadID: uploadID, Version: 5, Index: 0}, string(parkID)); err != nil {
		t.Fatal(err)
	}
	receive(t, s, 5, 0, "CancelTimer", 8)
	receive(t, s, 5, 1, "Commit", 8)
}

func TestWriteLegacyCommandReceipt(t *testing.T) {
	s := open(t)
	if err := s.Create(t.Context(), "legacy-receipt"); err != nil {
		t.Fatal(err)
	}
	if v, err := s.ApplyOnce(t.Context(), "legacy-receipt", "begin", 0, m.InputBegin(42)); err != nil || v != 1 {
		t.Fatalf("old writer returned %d, %v", v, err)
	}
	if err := s.Apply(t.Context(), "legacy-receipt", 1, m.InputSent(7)); err != nil {
		t.Fatal(err)
	}
}

func TestRecoverLegacyCommandReceipt(t *testing.T) {
	s := open(t)
	if v, err := s.ApplyOnce(t.Context(), "legacy-receipt", "begin", 0, m.InputBegin(42)); err != nil || v != 1 {
		t.Fatalf("old receipt returned %d, %v", v, err)
	}
	if _, err := s.ApplyOnce(t.Context(), "legacy-receipt", "begin", 2, m.InputBegin(43)); !errors.Is(err, durable.ErrCommandReuse) {
		t.Fatalf("changed input returned %v", err)
	}
}
