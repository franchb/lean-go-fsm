package kiosk_test

import (
	"errors"
	"slices"
	"testing"

	k "example.org/kiosk"
	old "example.org/kiosk/checkout"
	next "example.org/kiosk/revised"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestUpgrade(t *testing.T) {
	upgraded, err := gotable.Upgrade(k.Order, k.Candidate(false))
	if err != nil || len(upgraded.Properties) != len(k.Order.Properties) || len(upgraded.Progress) != len(k.Order.Progress) || !upgraded.StrictCoverage {
		t.Fatal(err, upgraded)
	}
	_, err = gotable.Upgrade(k.Order, k.Candidate(true))
	var v *gotable.Violation
	if !errors.As(err, &v) || len(v.Trace) != 2 || v.Trace[1].Event != "decline" {
		t.Fatal(v, err)
	}
	states := []old.State{old.StateCreated(), old.StateAwaiting(), old.StatePaid(), old.StateShipped(), old.StateCancelled()}
	targets := []next.State{next.StateCreated(), next.StateAwaiting(), next.StatePaid(), next.StateShipped(), next.StateCancelled()}
	events := []old.Event{old.EventSubmit(), old.EventConfirmPayment(), old.EventShip(), old.EventCancel()}
	inputs := []next.Event{next.EventSubmit(), next.EventConfirmPayment(), next.EventShip(), next.EventCancel()}
	for i, s := range states {
		for j, e := range events {
			a, aa := old.Step(s, e)
			b, bb := next.Step(targets[i], inputs[j])
			if a.String() != b.String() || old.Enabled(s, e) != next.Enabled(targets[i], inputs[j]) ||
				!slices.EqualFunc(aa, bb, func(x old.Action, y next.Action) bool { return x.String() == y.String() }) {
				t.Fatal(s, e, a, b, aa, bb)
			}
		}
	}
	if s, log := next.Step(next.StateAwaiting(), next.EventDecline()); s != next.StateCancelled() || len(log) != 0 {
		t.Fatal(s, log)
	}
}
