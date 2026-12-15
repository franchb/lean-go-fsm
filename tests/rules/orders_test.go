package policy_test

import (
	"encoding/json"
	"errors"
	p "example.org/policy"
	m "example.org/policy/orders"
	"github.com/franchb/lean-go-fsm/gotable"
	"slices"
	"testing"
)

func TestTwoOrders(t *testing.T) {
	s, _ := m.Start()
	for range 2 {
		if m.Enabled(s, m.EventShip()) {
			t.Fatal("unpaid order")
		}
		s, _ = m.Step(s, m.EventConfirmPayment())
		if m.Enabled(s, m.EventNewOrder()) {
			t.Fatal("unexpected boundary")
		}
		s, _ = m.Step(s, m.EventNewOrder())
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		s = m.Initial()
		if err := json.Unmarshal(raw, &s); err != nil {
			t.Fatal(err)
		}
		var actions []m.Action
		s, actions = m.Step(s, m.EventShip())
		if !slices.Equal(actions, []m.Action{m.ActionDispatch()}) || m.Enabled(s, m.EventShip()) {
			t.Fatal(s, actions)
		}
		s, _ = m.Step(s, m.EventNewOrder())
	}
}

func TestUnpaidSecondOrder(t *testing.T) {
	bad := p.Orders
	bad.Rows = slices.Clone(bad.Rows)
	bad.Rows[2].Target = p.Ready
	_, err := bad.Check()
	var v *gotable.Violation
	if !errors.As(err, &v) || v.Rule.Kind != "requires-before" || len(v.Trace) != 4 || v.Trace[2].Event != "newOrder" {
		t.Fatal(err)
	}
	bad.Rows[2].Target = p.Awaiting
	bad.Rows[1].Actions = []p.Action{p.Dispatch, p.Dispatch}
	if _, err := bad.Check(); !errors.As(err, &v) || v.Rule.Kind != "at-most-once" {
		t.Fatal(err)
	}
}
