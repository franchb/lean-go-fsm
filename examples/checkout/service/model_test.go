package service

import (
	"encoding/json"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"testing"
)

func TestCheckoutAndStaleResult(t *testing.T) {
	raw, err := initial()
	if err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct{ kind, id, phase, reason string }{
		{"pay", "", "charging", ""}, {"ok", "wrong", "charging", "stale-result"},
		{"ok", "charge-1-0", "reserving", ""}, {"ok", "reserve-3-0", "ready", ""},
		{"ship", "", "shipping", ""}, {"ok", "ship-5-0", "delivered", ""},
	} {
		d, err := transition(raw, command{tc.kind, tc.id})
		if err != nil || d.Reason != tc.reason || d.Reply.Phase != tc.phase || d.Accepted != (tc.reason == "") {
			t.Fatal(i, d, err)
		}
		if tc.reason != "" && len(d.Effects) > 0 {
			t.Fatal(d.Effects)
		}
		raw = d.Snapshot
	}
	if s, err := restore(raw); err != nil || s.State != order.StateDelivered() || s.Pending != "" {
		t.Fatal(s, err)
	}
}

func TestMalformedRollback(t *testing.T) {
	s := Snapshot{Schema: 1, Version: 6, State: order.StateRefunding(), Phase: "rollback", Pending: "refund-6-0"}
	for _, stack := range [][]string{nil, {"refund", "release"}} {
		s.Confirmed = stack
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := transition(b, command{"ok", s.Pending}); err == nil {
			t.Fatal("accepted invalid compensation")
		}
	}
}
