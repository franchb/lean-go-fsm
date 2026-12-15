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

func TestMigratePaidOrders(t *testing.T) {
	next := p.Orders
	next.Events = append(slices.Clone(next.Events), "decline")
	next.Rows = append(slices.Clone(next.Rows), p.Row{Source: p.Awaiting, Event: "decline", Target: p.Done})
	effective, err := gotable.Upgrade(p.Orders, next)
	if err != nil {
		t.Fatal(err)
	}
	var old, newer bytes.Buffer
	if err = p.Orders.Write(&old); err != nil {
		t.Fatal(err)
	}
	if err = effective.Write(&newer); err != nil {
		t.Fatal(err)
	}
	pay := gotable.Observation{Event: "confirmPayment", Handled: true, State: "ready"}
	ship := gotable.Observation{Event: "ship", Handled: true, State: "done", Actions: []string{"dispatch"}}
	reset := gotable.Observation{Event: "newOrder", Handled: true, State: "awaiting"}
	history := []gotable.Observation{pay, ship, reset, pay, {Event: "cancel", Handled: true, State: "done"}, reset, pay, ship}
	for cut := 0; cut <= len(history); cut++ {
		live, err := audit.NewMonitor("awaiting", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = live.Replay(history[:cut]); err != nil {
			t.Fatal(err)
		}
		snapshot, err := live.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = gotable.RestoreMonitor(newer.String(), snapshot); !errors.Is(err, gotable.ErrCheckpoint) {
			t.Fatal("ordinary restore accepted old model", err)
		}
		migrated, err := gotable.MigrateMonitor(old.String(), newer.String(), snapshot)
		if err != nil {
			t.Fatal(cut, err)
		}
		reference, err := gotable.StartMonitor(newer.String(), "awaiting", nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = reference.Replay(history[:cut]); err != nil {
			t.Fatal(err)
		}
		a, _ := migrated.Checkpoint()
		b, _ := reference.Checkpoint()
		if !bytes.Equal(a, b) {
			t.Fatal("diverged at cut", cut)
		}
		resumed, err := gotable.RestoreMonitor(newer.String(), a)
		if err != nil {
			t.Fatal(err)
		}
		if err = resumed.Replay(history[cut:]); err != nil {
			t.Fatal(err)
		}
		if err = resumed.Observe(ship); !errors.Is(err, gotable.ErrDiverged) {
			t.Fatal("duplicate shipment", err)
		}
		if err = resumed.Replay([]gotable.Observation{reset, {Event: "decline", Handled: true, State: "done"}}); err != nil {
			t.Fatal(err)
		}
	}
}
