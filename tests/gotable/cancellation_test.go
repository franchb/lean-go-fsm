package kiosk_test

import (
	"errors"
	"slices"
	"testing"

	k "example.org/kiosk"
	m "example.org/kiosk/cancellation"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestCancellationClosure(t *testing.T) {
	s, _ := m.Step(m.Initial(), m.EventCancel())
	done, _ := m.Step(s, m.EventAck())
	if s != m.StateCancelling() || done != m.StateCancelled() {
		t.Fatal(s, done)
	}
	if next, log := m.Step(done, m.EventInspect()); next != done || !slices.Equal(log, []m.Action{m.ActionAudit()}) {
		t.Fatal("an absorbing state can emit an action", next, log)
	}

	bad := k.SilentEscape
	bad.Properties = nil
	_, err := gotable.Upgrade(k.Cancellation, bad)
	var v *gotable.Violation
	if !errors.Is(err, gotable.ErrIncompatible) || !errors.As(err, &v) || v.Rule.Kind != "closed-set" ||
		len(v.Trace) != 2 || v.Trace[0].Event != "cancel" || v.Trace[1].Event != "inspect" ||
		v.Trace[1].Target != "active" || len(v.Trace[1].Actions) != 0 {
		t.Fatal("expected inherited closure to catch the silent escape", err)
	}
}

func TestExplicitRefusal(t *testing.T) {
	done := m.StateCancelled()
	for _, event := range []m.Event{m.EventAck(), m.EventCancel()} {
		next, log := m.Step(done, event)
		if next != done || len(log) != 0 || m.Enabled(done, event) != (event == m.EventAck()) {
			t.Fatal("duplicate acknowledgement must be handled and cancel refused", event, next, log)
		}
	}
	var v *gotable.Violation
	_, err := k.SilentCancel.Check()
	if !errors.As(err, &v) || v.Rule.Kind != "refused" || len(v.Trace) != 3 ||
		v.Trace[2].Event != "cancel" || v.Trace[2].Target != "cancelled" || len(v.Trace[2].Actions) != 0 {
		t.Fatal("expected the handled cancel to violate only refusal", err)
	}
}
