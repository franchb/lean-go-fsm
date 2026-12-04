package upgrade_test

import (
	"context"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload/durable"
	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

const uploadID = "upload"

func open(t *testing.T) *durable.Store {
	t.Helper()
	store, err := durable.Open("outbox.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return store
}

func apply(t *testing.T, s *durable.Store, version int64, input m.Input) {
	t.Helper()
	if err := s.Apply(t.Context(), uploadID, version, input); err != nil {
		t.Fatal(err)
	}
}

func receive(t *testing.T, s *durable.Store, version int64, index int, kind string, attempt uint64) {
	t.Helper()
	want := durable.Delivery{ID: durable.ActionID{UploadID: uploadID, Version: version, Index: index}, Kind: kind, Data: m.Data{Part: 42, Attempt: attempt}}
	var got durable.Delivery
	ok, err := s.DeliverNext(t.Context(), uploadID, func(_ context.Context, d durable.Delivery) error { got = d; return nil })
	if !ok || err != nil || got != want {
		t.Fatalf("delivery = %+v, %v, %v; want %+v", got, ok, err, want)
	}
}

func TestWriteOldOutbox(t *testing.T) {
	s := open(t)
	if err := s.Create(t.Context(), uploadID); err != nil {
		t.Fatal(err)
	}
	apply(t, s, 0, m.InputBegin(42))
	apply(t, s, 1, m.InputSent(7))
	receive(t, s, 1, 0, "SendPart", 0)
	receive(t, s, 2, 0, "ArmTimer", 7)
	apply(t, s, 2, m.InputPause())
	apply(t, s, 3, m.InputResume(8))
}

func TestDeliverAfterUpgrade(t *testing.T) {
	s := open(t)
	snap, err := s.Load(t.Context(), uploadID)
	if err != nil || snap.Version != 4 || snap.Session.Data != (m.Data{Part: 42, Attempt: 8}) {
		t.Fatalf("restored %+v, %v", snap, err)
	}
	receive(t, s, 3, 0, "CancelTimer", 7)
	receive(t, s, 4, 0, "ArmTimer", 8)
	apply(t, s, 4, m.InputAck(42, 8))
}

func TestOldWorkerRejectsNewPayload(t *testing.T) {
	s := open(t)
	ok, err := s.DeliverNext(t.Context(), uploadID, func(context.Context, durable.Delivery) error { t.Fatal("old reader handled a new payload"); return nil })
	if ok || err == nil {
		t.Fatalf("old reader returned %v, %v", ok, err)
	}
}

func TestResumeNewOutbox(t *testing.T) {
	s := open(t)
	receive(t, s, 5, 0, "CancelTimer", 8)
	receive(t, s, 5, 1, "Commit", 8)
	ok, err := s.DeliverNext(t.Context(), uploadID, func(context.Context, durable.Delivery) error {
		t.Fatal("redelivered an acknowledged action")
		return nil
	})
	if ok || err != nil {
		t.Fatalf("empty queue returned %v, %v", ok, err)
	}
}
