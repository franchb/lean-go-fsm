package kiosk_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	k "example.org/kiosk"
	m "example.org/kiosk/checkout"
	"github.com/franchb/lean-go-fsm/gotable"
)

func unsafeOrder() gotable.Table[k.State, k.Event, k.Action] {
	bad := k.Order
	bad.Rows = append(bad.Rows, gotable.Row[k.State, k.Event, k.Action]{Source: k.Awaiting, Event: k.Ship, Target: k.Shipped, Actions: []k.Action{k.Dispatch}})
	return bad
}

func TestRejectEarlyDispatch(t *testing.T) {
	dest := t.TempDir()
	err := unsafeOrder().Generate(context.Background(), filepath.Join(dest, "model"), filepath.Join(dest, "machine"))
	if err == nil || !strings.Contains(err.Error(), "dispatch") {
		t.Fatal(err)
	}
	var violation *gotable.Violation
	if !errors.As(err, &violation) || len(violation.Trace) != 2 ||
		violation.Trace[0].Event != "submit" || violation.Trace[1].Event != "ship" {
		t.Fatal(err)
	}
	ref, err := unsafeOrder().Compile()
	if err != nil {
		t.Fatal(err)
	}
	state, _ := ref.Start()
	if err := violation.Replay(string(state), nil, func(event string) (string, []string, bool, error) {
		next, actions, ok := ref.Step(state, k.Event(event))
		state = next
		var got []string
		for _, a := range actions {
			got = append(got, string(a))
		}
		return string(next), got, ok, nil
	}); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(dest); err != nil || len(files) > 0 {
		t.Fatal(files, err)
	}
}

func TestPaymentGate(t *testing.T) {
	state := m.Initial()
	for _, event := range []m.Event{m.EventConfirmPayment(), m.EventSubmit(), m.EventShip()} {
		next, log := m.Step(state, event)
		if len(log) != 0 {
			t.Fatal("premature dispatch", log)
		}
		state = next
	}
	if state != m.StateAwaiting() {
		t.Fatal(state)
	}
	paid, _ := m.Step(state, m.EventConfirmPayment())
	next, log := m.Step(paid, m.EventShip())
	if next != m.StateShipped() || len(log) != 1 || log[0] != m.ActionDispatch() {
		t.Fatal(next, log)
	}
	cancelled, _ := m.Step(paid, m.EventCancel())
	if _, log := m.Step(cancelled, m.EventShip()); len(log) != 0 {
		t.Fatal(log)
	}
}

func TestVacuousCheckout(t *testing.T) {
	bad := k.Order
	bad.Rows = append(bad.Rows[:2:2], bad.Rows[3:]...)
	report, err := bad.Coverage()
	if err != nil || len(report.Vacuous) != 2 || report.Actions[0].Reachable {
		t.Fatal(report, err)
	}
	if _, err := bad.Check(); !errors.Is(err, gotable.ErrUncovered) {
		t.Fatal("unreachable shipping passed", err)
	}
	report, err = k.Order.Coverage()
	if err != nil || report.RequireAll() != nil || len(report.Vacuous) != 0 {
		t.Fatal(report, err)
	}
	trace := report.Actions[0].Events
	if strings.Join(trace, ",") != "submit,confirmPayment,ship" {
		t.Fatal(trace)
	}
}

func TestRefundOrder(t *testing.T) {
	s, _ := m.Step(m.Initial(), m.EventSubmit())
	paid, charge := m.Step(s, m.EventConfirmPayment())
	if len(charge) != 1 || charge[0] != m.ActionCharge() {
		t.Fatal(charge)
	}
	_, undo := m.Step(paid, m.EventCancel())
	if len(undo) != 2 || undo[0] != m.ActionRelease() || undo[1] != m.ActionRefund() {
		t.Fatal(undo)
	}
	for _, actions := range [][]k.Action{{k.Refund, k.Release}, {k.Charge, k.Release, k.Refund}} {
		bad := k.Order
		bad.Rows = append([]gotable.Row[k.State, k.Event, k.Action](nil), bad.Rows...)
		bad.Rows[4].Actions = actions
		_, err := bad.Check()
		var v *gotable.Violation
		if !errors.As(err, &v) || len(v.Trace) != 3 {
			t.Fatal(actions, err)
		}
	}
}

func TestProgressCertificates(t *testing.T) {
	certs, err := k.Order.ProgressCertificates()
	if err != nil || len(certs) != 3 || certs[2].Bound != 2 || certs[0].Bound != 3 || certs[1].Bound != 3 {
		t.Fatal(certs, err)
	}
	short := k.Order
	short.Progress = []gotable.ProgressRule{gotable.Within(2, k.Shipped, k.Cancelled)}
	_, err = short.Check()
	var failure *gotable.ProgressError
	if !errors.As(err, &failure) || failure.Problem != "bound" {
		t.Fatal(err)
	}
	loop := k.Order
	loop.Progress = []gotable.ProgressRule{gotable.Eventually(k.Shipped, k.Cancelled)}
	loop.Rows = append(loop.Rows, gotable.Row[k.State, k.Event, k.Action]{Source: k.Awaiting, Event: k.Submit, Target: k.Awaiting})
	if _, err := loop.Check(); !errors.As(err, &failure) || failure.Problem != "cycle" || failure.CycleStart < 0 {
		t.Fatal(err)
	}
}
