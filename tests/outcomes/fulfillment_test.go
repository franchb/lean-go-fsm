package reservation_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	r "example.org/reservation"
	m "example.org/reservation/fulfillment"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestResultRules(t *testing.T) {
	var buf bytes.Buffer
	if err := r.Fulfillment.Write(&buf); err != nil {
		t.Fatal(err)
	}
	live, err := gotable.StartMonitorPair(buf.String(), "empty", nil)
	if err != nil {
		t.Fatal(err)
	}
	s := m.Initial()
	for i, step := range []struct {
		event         m.Event
		label, result string
		state         m.State
		name          string
		grant         bool
		budget        uint
	}{
		{m.EventRetry(), "retry", "SoldOut", m.StateEmpty(), "empty", false, 0},
		{m.EventStock(), "stock", "Available", m.StateStocked(), "stocked", false, 0},
		{m.EventRetry(), "retry", "Reserved", m.StatePacking(), "packing", true, 2},
		{m.EventSend(), "send", "", m.StatePacking(), "packing", true, 2},
		{m.EventRetry(), "retry", "SoldOut", m.StateChecked(), "checked", true, 1},
		{m.EventSend(), "send", "Shipped", m.StateDone(), "done", false, 0},
	} {
		d := m.Decide(s, step.event)
		if d.Result != step.result || d.Handled != (step.result != "") || d.State != step.state {
			t.Fatal(i, d)
		}
		var effects []string
		for _, a := range d.Actions {
			if a != m.ActionShip() {
				t.Fatal(a)
			}
			effects = append(effects, "ship")
		}
		if err := live.ObserveDecision(gotable.ObservedDecision{Observation: gotable.Observation{Event: step.label, Handled: d.Handled, State: step.name, Actions: effects}, Result: d.Result}); err != nil {
			t.Fatal(i, err)
		}
		if live.Memory().Flags[0] != step.grant || live.Status()[0].Remaining != step.budget || live.Status()[0].Pending != (step.budget > 0) {
			t.Fatal(i, live.Memory())
		}
		s = d.State
	}
	bad := r.Fulfillment
	bad.Rows = slices.Clone(bad.Rows)
	bad.Rows[0].Target = "checked"
	var violation *gotable.Violation
	if _, err := bad.Check(); !errors.As(err, &violation) || len(violation.Trace) != 2 {
		t.Fatal(err)
	}
}
