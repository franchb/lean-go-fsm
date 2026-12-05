package door_test

import (
	"errors"
	"testing"

	"example.org/door"
	model "example.org/door/machine"
	"github.com/looplab/fsm"
)

func TestImportedDoor(t *testing.T) {
	states := map[string]model.State{
		"closed": model.StateClosed(), "ajar": model.StateAjar(), "open": model.StateOpen(),
	}
	events := map[string]model.Event{
		"open": model.EventOpen(), "nudge": model.EventNudge(), "close": model.EventClose(), "knock": model.EventKnock(),
	}
	if initial := door.NewDoor().Current(); model.Initial() != states[initial] {
		t.Fatalf("initial = %v, looplab = %q", model.Initial(), initial)
	}
	for from, state := range states {
		for name, event := range events {
			t.Run(from+"/"+name, func(t *testing.T) {
				upstream := door.NewDoor()
				upstream.SetState(from)
				can := upstream.Can(name)
				if got := model.Enabled(state, event); got != can {
					t.Fatalf("Enabled = %t, looplab Can = %t", got, can)
				}
				err := upstream.Event(t.Context(), name)
				target := upstream.Current()
				checkUpstreamError(t, err, can, target == from)
				want, known := states[target]
				next, actions := model.Step(state, event)
				if !known || next != want || len(actions) != 0 {
					t.Fatalf("Step = %v, %v; looplab = %q", next, actions, target)
				}
			})
		}
	}
}

func checkUpstreamError(t *testing.T, err error, can, sameState bool) {
	t.Helper()
	switch {
	case !can:
		var missing fsm.InvalidEventError
		if !errors.As(err, &missing) {
			t.Fatalf("missing row: %v", err)
		}
	case sameState:
		var loop fsm.NoTransitionError
		if !errors.As(err, &loop) {
			t.Fatalf("explicit self-loop: %v", err)
		}
	case err != nil:
		t.Fatal(err)
	}
}
