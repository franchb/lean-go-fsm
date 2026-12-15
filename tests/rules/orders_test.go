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

func TestCancelAndRegrant(t *testing.T) {
	s, _ := m.Start()
	for _, e := range []m.Event{m.EventConfirmPayment(), m.EventCancel(), m.EventNewOrder()} {
		if !m.Enabled(s, e) {
			t.Fatal(s, e)
		}
		s, _ = m.Step(s, e)
	}
	if m.Enabled(s, m.EventShip()) {
		t.Fatal("surviving permission")
	}
	s, _ = m.Step(s, m.EventConfirmPayment())
	s, a := m.Step(s, m.EventShip())
	if !slices.Equal(a, []m.Action{m.ActionDispatch()}) || m.Enabled(s, m.EventShip()) {
		t.Fatal(s, a)
	}
}

func TestSpentAndRevoked(t *testing.T) {
	for _, i := range []int{1, 3} {
		bad := p.Orders
		bad.Properties = []gotable.Property{gotable.Consumes(p.Dispatch, p.Pay, p.Cancel)}
		bad.Rows = slices.Clone(bad.Rows)
		bad.Rows[i].Target = p.Ready
		_, err := bad.Check()
		var v *gotable.Violation
		if !errors.As(err, &v) || len(v.Trace) != 3 || v.Trace[1].Event != string(bad.Rows[i].Event) || v.Trace[2].Event != "ship" {
			t.Fatal(err)
		}
	}
}

func TestProgressOnLaterOrders(t *testing.T) {
	certs, err := p.Orders.ProgressCertificates()
	if err != nil || len(certs) != 2 || certs[0].Bound != 1 || certs[1].Bound != 2 {
		t.Fatal(certs, err)
	}
	bad := p.Orders
	bad.Progress = []gotable.ProgressRule{gotable.After(p.Pay, gotable.Eventually(p.Done))}
	bad.States = append(slices.Clone(bad.States), "second", "stuck")
	bad.Rows = slices.Clone(bad.Rows)
	bad.Rows[2].Target = "second"
	bad.Rows = append(bad.Rows, p.Row{Source: "second", Event: p.Pay, Target: "stuck"}, p.Row{Source: "stuck", Event: p.Ship, Target: "stuck"})
	_, err = bad.Check()
	var v *gotable.ProgressError
	if !errors.As(err, &v) || v.Problem != "cycle" || v.CycleStart != 4 || !slices.Equal(v.Events, []string{"confirmPayment", "ship", "newOrder", "confirmPayment", "ship"}) {
		t.Fatal(err)
	}
}
