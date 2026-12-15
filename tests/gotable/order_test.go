package kiosk_test

import (
	"context"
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
