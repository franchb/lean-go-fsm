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

	bad := k.SilentEscape()
	bad.Properties = nil
	_, err := gotable.Upgrade(k.Cancellation, bad)
	var v *gotable.Violation
	if !errors.Is(err, gotable.ErrIncompatible) || !errors.As(err, &v) || v.Rule.Kind != "closed-set" ||
		len(v.Trace) != 2 || v.Trace[0].Event != "cancel" || v.Trace[1].Event != "inspect" ||
		v.Trace[1].Target != "active" || len(v.Trace[1].Actions) != 0 {
		t.Fatal("expected inherited closure to catch the silent escape", err)
	}
}
