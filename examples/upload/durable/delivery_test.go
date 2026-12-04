package durable

import (
	"context"
	"errors"
	"math"
	"path/filepath"
	"slices"
	"sync"
	"testing"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

func TestReplayUsesStoredPayloadAndOrder(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upload.db")
	writer := openStore(t, path)
	waiting(t, writer)
	if err := writer.Apply(ctx, "upload", 2, machine.InputAck(42, math.MaxUint64)); err != nil {
		t.Fatal(err)
	}

	s := openStore(t, path)
	var first Delivery
	failure := errors.New("destination unavailable")
	if ok, err := s.DeliverNext(ctx, "upload", func(_ context.Context, d Delivery) error {
		first = d
		return failure
	}); ok || !errors.Is(err, failure) {
		t.Fatalf("failed delivery = %v, %v", ok, err)
	}

	var got []Delivery
	var mu sync.Mutex
	handle := func(_ context.Context, d Delivery) error {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, d)
		return nil
	}
	// Two independent connections compete to relay the same upload.
	var wg sync.WaitGroup
	for _, relay := range []*Store{s, writer} {
		wg.Go(func() {
			for {
				ok, err := relay.DeliverNext(ctx, "upload", handle)
				if err != nil && !errors.Is(err, ErrDeliveryInFlight) {
					t.Error(err)
				}
				if !ok {
					return
				}
			}
		})
	}
	wg.Wait()
	base := machine.Data{Part: 42}
	sent := machine.Data{Part: 42, Attempt: math.MaxUint64}
	want := []Delivery{
		{ActionID{"upload", 1, 0}, "SendPart", base},
		{ActionID{"upload", 2, 0}, "ArmTimer", sent},
		{ActionID{"upload", 3, 0}, "CancelTimer", sent},
		{ActionID{"upload", 3, 1}, "Commit", sent},
	}
	if !slices.Equal(got, want) || first != want[0] {
		t.Fatalf("initial attempt %+v, deliveries %+v; want %+v", first, got, want)
	}
}
