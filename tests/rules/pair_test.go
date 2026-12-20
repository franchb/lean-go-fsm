package policy_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"

	p "example.org/policy"
	"example.org/policy/audit"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestUpgradeOutstanding(t *testing.T) {
	before := p.Orders
	next := before
	next.Events = append(slices.Clone(next.Events), "decline")
	next.Rows = append(slices.Clone(next.Rows), p.Row{Source: p.Awaiting, Event: "decline", Target: p.Done})
	effective, err := gotable.Upgrade(before, next)
	if err != nil {
		t.Fatal(err)
	}
	var old, up bytes.Buffer
	if err = before.Write(&old); err != nil {
		t.Fatal(err)
	}
	if err = effective.Write(&up); err != nil {
		t.Fatal(err)
	}
	pay := gotable.Observation{Event: "confirmPayment", State: "ready", Handled: true}
	ship := gotable.Observation{Event: "ship", State: "done", Handled: true, Actions: []string{"dispatch"}}
	reset := gotable.Observation{Event: "newOrder", State: "awaiting", Handled: true}
	miss := gotable.Observation{Event: "newOrder", State: "ready"}
	history := []gotable.Observation{pay, ship, reset, pay, miss}
	reference, err := gotable.StartMonitorPair(up.String(), "awaiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	previous, err := audit.NewMonitorPair("awaiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range history {
		if err = reference.Observe(o); err != nil {
			t.Fatal(err)
		}
		if err = previous.Observe(o); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := previous.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = gotable.MigrateMonitorPair(old.String(), up.String(), raw, 4); !errors.Is(err, gotable.ErrCheckpoint) {
		t.Fatal(err)
	}
	live, err := gotable.MigrateMonitorPair(old.String(), up.String(), raw, 5)
	if err != nil {
		t.Fatal(err)
	}
	if live.Status()[0].Remaining != 1 || !live.Status()[1].Pending {
		t.Fatal(live.Status())
	}
	a, _ := live.Checkpoint()
	b, _ := reference.Checkpoint()
	if !bytes.Equal(a, b) {
		t.Fatal("migrated status differs from replay")
	}
	live, err = gotable.RestoreMonitorPair(up.String(), a, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err = live.Observe(pay); err == nil || live.Position() != 5 {
		t.Fatal(err)
	}
	for _, o := range []gotable.Observation{ship, reset, {Event: "decline", Handled: true, State: "done"}} {
		if err = live.Observe(o); err != nil {
			t.Fatal(err)
		}
	}
	if live.Status()[0].Pending || live.Status()[1].Pending || live.Position() != 8 {
		t.Fatal(live.Status())
	}
}
