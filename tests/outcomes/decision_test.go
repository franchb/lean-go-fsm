package reservation_test

import (
	"slices"
	"testing"

	r "example.org/reservation"
	m "example.org/reservation/machine"
)

func TestDecide(t *testing.T) {
	spec := r.Table()
	ref, err := spec.Compile()
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]m.State{"new": m.StateNew(), "declined": m.StateDeclined(), "held": m.StateHeld()}
	events := map[string]m.Event{"reserveAvailable": m.EventReserveAvailable(), "reserveUnavailable": m.EventReserveUnavailable(), "retry": m.EventRetry(), "confirm": m.EventConfirm(), "audit": m.EventAudit()}
	actions := map[string]m.Action{"hold": m.ActionHold(), "log": m.ActionLog()}
	for _, s := range spec.States {
		for _, e := range spec.Events {
			want := ref.Decide(s, e)
			got := m.Decide(states[s], events[e])
			next, out := m.Step(states[s], events[e])
			if got.Handled != want.Handled || got.Handled != m.Enabled(states[s], events[e]) || got.Result != want.Result ||
				got.State != states[want.State] || got.State != next || !slices.Equal(got.Actions, out) ||
				!slices.EqualFunc(got.Actions, want.Actions, func(a m.Action, b string) bool { return a == actions[b] }) {
				t.Fatalf("%s/%s: got %+v, want %+v", s, e, got, want)
			}
		}
	}
}
