package snapshots_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	defaults "example.org/snapshots/defaults"
	plain "example.org/snapshots/plain"
)

func sameLabels[A, B fmt.Stringer](left []A, right []B) bool {
	return slices.EqualFunc(left, right, func(a A, b B) bool { return a.String() == b.String() })
}

func TestSnapshotMethods(t *testing.T) {
	var saved defaults.State
	var _ json.Marshaler = saved
	var _ json.Unmarshaler = &saved
	var state plain.State
	if _, ok := any(&state).(json.Marshaler); ok {
		t.Error("snapshot=none retained MarshalJSON")
	}
	if _, ok := any(&state).(json.Unmarshaler); ok {
		t.Error("snapshot=none retained UnmarshalJSON")
	}
}

func TestOrder(t *testing.T) {
	if defaults.Initial().String() != plain.Initial().String() {
		t.Fatal("different initial states")
	}
	for _, pair := range []struct {
		s defaults.State
		p plain.State
	}{
		{defaults.StateCreated(), plain.StateCreated()},
		{defaults.StatePaid(), plain.StatePaid()},
		{defaults.StateShipped(), plain.StateShipped()},
		{defaults.StateDelivered(), plain.StateDelivered()},
		{defaults.StateRefunding(), plain.StateRefunding()},
		{defaults.StateCancelled(), plain.StateCancelled()},
	} {
		t.Run(pair.s.String(), func(t *testing.T) {
			checkInspection(t, pair.s, pair.p)
			checkDecisions(t, pair.s, pair.p)
		})
	}
}

func checkInspection(t *testing.T, s defaults.State, p plain.State) {
	if s.String() != p.String() || !sameLabels(defaults.EnabledEvents(s), plain.EnabledEvents(p)) {
		t.Errorf("inspection differs at %s", s)
	}
	for _, n := range []struct {
		a defaults.Node
		b plain.Node
	}{
		{defaults.NodeCreated(), plain.NodeCreated()},
		{defaults.NodePaid(), plain.NodePaid()},
		{defaults.NodeShipped(), plain.NodeShipped()},
		{defaults.NodeDelivered(), plain.NodeDelivered()},
		{defaults.NodeRefunding(), plain.NodeRefunding()},
		{defaults.NodeCancelled(), plain.NodeCancelled()},
	} {
		if defaults.InState(s, n.a) != plain.InState(p, n.b) {
			t.Errorf("membership differs at %s/%s", s, n.a)
		}
	}
}

func checkDecisions(t *testing.T, s defaults.State, p plain.State) {
	for _, e := range []struct {
		a defaults.Event
		b plain.Event
	}{
		{defaults.EventPay(), plain.EventPay()},
		{defaults.EventShip(), plain.EventShip()},
		{defaults.EventDeliver(), plain.EventDeliver()},
		{defaults.EventCancel(), plain.EventCancel()},
		{defaults.EventRefund(), plain.EventRefund()},
	} {
		next, actions := defaults.Step(s, e.a)
		other, emitted := plain.Step(p, e.b)
		if defaults.Enabled(s, e.a) != plain.Enabled(p, e.b) ||
			next.String() != other.String() || !sameLabels(actions, emitted) {
			t.Errorf("dispatch differs at %s/%s", s, e.a)
		}
	}
}
