package reservation_test

import (
	"slices"
	"testing"

	m "example.org/reservation/machine"
	p "example.org/reservation/plain"
)

func TestSnapshotModeDoesNotChangeReplies(t *testing.T) {
	states := []struct {
		with    m.State
		without p.State
	}{
		{m.StateNew(), p.StateNew()},
		{m.StateHeld(), p.StateHeld()},
		{m.StateDeclined(), p.StateDeclined()},
	}
	events := []struct {
		with    m.Event
		without p.Event
	}{
		{m.EventReserveAvailable(), p.EventReserveAvailable()},
		{m.EventReserveUnavailable(), p.EventReserveUnavailable()},
		{m.EventRetry(), p.EventRetry()},
		{m.EventConfirm(), p.EventConfirm()},
		{m.EventAudit(), p.EventAudit()},
	}
	for _, state := range states {
		for _, event := range events {
			a := m.Decide(state.with, event.with)
			b := p.Decide(state.without, event.without)
			if a.Result != b.Result || a.Handled != b.Handled || a.State.String() != b.State.String() ||
				!slices.EqualFunc(a.Actions, b.Actions, func(x m.Action, y p.Action) bool { return x.String() == y.String() }) {
				t.Fatalf("%v/%v: %+v vs %+v", state.with, event.with, a, b)
			}
		}
	}
}
