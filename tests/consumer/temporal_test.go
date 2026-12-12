package consumer_test

import (
	"slices"
	"testing"

	m "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/temporal"
)

func TestOrderTemporal(t *testing.T) {
	type edge = temporal.Edge[m.State, m.Event]
	next := func(s m.State) []edge {
		var out []edge
		for _, e := range m.EnabledEvents(s) {
			dest, _ := m.Step(s, e)
			out = append(out, edge{Event: e, To: dest})
		}
		return out
	}
	goal := func(s m.State) bool { return s == m.StateDelivered() || s == m.StateCancelled() }
	safe := func(s m.State) bool { return !goal(s) || len(next(s)) == 0 }
	for _, s := range []m.State{m.StateCreated(), m.StatePaid(), m.StateShipped(), m.StateDelivered(), m.StateRefunding(), m.StateCancelled()} {
		if w := temporal.Check(s, 4, next, safe, goal); w != nil {
			t.Fatal(w)
		}
	}
	w := temporal.Check(m.Initial(), 3, next, safe, goal)
	if w == nil || w.Problem != temporal.Bound || !slices.Equal(w.Events, []m.Event{m.EventPay(), m.EventShip(), m.EventCancel()}) {
		t.Fatal(w)
	}
	s := m.Initial()
	for i, e := range w.Events {
		if !m.Enabled(s, e) {
			t.Fatal(s, e)
		}
		s, _ = m.Step(s, e)
		if s != w.States[i+1] {
			t.Fatal(s, w)
		}
	}
	if s != m.StateRefunding() || goal(s) {
		t.Fatal(s)
	}
}

func TestTemporalFailures(t *testing.T) {
	type edge = temporal.Edge[int, string]
	safe := func(s int) bool { return s != 9 }
	goal := func(s int) bool { return s == 4 }
	for _, tc := range []struct {
		to   int
		want temporal.Problem
	}{
		{9, temporal.Unsafe}, {1, temporal.Cycle}, {2, temporal.DeadEnd},
	} {
		next := func(s int) []edge {
			switch s {
			case 0:
				return []edge{{Event: "finish", To: 4}, {Event: "start", To: 1}}
			case 1:
				return []edge{{Event: "branch", To: tc.to}}
			}
			return nil
		}
		w := temporal.Check(0, 5, next, safe, goal)
		if w == nil || w.Problem != tc.want || !slices.Equal(w.States, []int{0, 1, tc.to}) || tc.to == 1 && w.CycleStart != 1 {
			t.Fatal(w)
		}
	}
	// Visiting the join by the short branch must not hide the longer one.
	join := func(s int) []edge {
		switch s {
		case 0:
			return []edge{{Event: "short", To: 1}, {Event: "long", To: 2}}
		case 2:
			return []edge{{Event: "join", To: 1}}
		default:
			return []edge{{Event: "end", To: 4}}
		}
	}
	if w := temporal.Check(0, 2, join, safe, goal); w == nil || w.Problem != temporal.Bound {
		t.Fatal(w)
	}
	if w := temporal.Check(4, 0, join, func(int) bool { return false }, goal); w == nil || w.Problem != temporal.Unsafe {
		t.Fatal(w)
	}
}
