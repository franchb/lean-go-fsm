package link_test

import (
	"maps"
	"slices"
	"testing"

	"example.org/link"
	model "example.org/link/guarded"
	"github.com/qmuntal/stateless"
)

// A score of 2 enters fast through queue, and 3 falls back to the parent
// permit into ordinary. The empty prefix starts at review.
var scorePrefixes = map[string][]uint8{"review": {}, "fast": {2}, "ordinary": {3}}

func routingAt(t *testing.T, leaf string) (*stateless.StateMachine, model.State) {
	t.Helper()
	sm, state := link.Routing(), model.Initial()
	for _, b := range scorePrefixes[leaf] {
		if err := sm.Fire("score", b); err != nil {
			t.Fatal(err)
		}
		state, _ = model.StepTrigger(state, model.InputScore(b))
	}
	if sm.MustState() != leaf {
		t.Fatalf("prefix reached %v, want %s", sm.MustState(), leaf)
	}
	return sm, state
}

func TestGuardedRouting(t *testing.T) {
	states := map[string]model.State{
		"review": model.StateReview(), "fast": model.StateFast(), "ordinary": model.StateOrdinary(),
	}
	nodes := map[string]model.Node{
		"review": model.NodeReview(), "fast": model.NodeFast(), "ordinary": model.NodeOrdinary(),
		"open": model.NodeOpen(), "queue": model.NodeQueue(),
	}
	triggers := map[string]func(uint8) model.Input{
		"score": model.InputScore, "hold": model.InputHold, "reset": model.InputReset,
	}
	for leaf := range scorePrefixes {
		for name, input := range triggers {
			t.Run(leaf+"/"+name, func(t *testing.T) {
				for value := range 256 {
					sm, state := routingAt(t, leaf)
					if state != states[leaf] {
						t.Fatalf("prefix reached %v, want %s", state, leaf)
					}
					b := uint8(value)
					can, err := sm.CanFire(name, b)
					if err != nil {
						t.Fatal(err)
					}
					accepted := model.EnabledTrigger(state, input(b))
					err = sm.Fire(name, b)
					next, actions := model.StepTrigger(state, input(b))
					want, known := states[sm.MustState().(string)]
					if accepted != can || accepted != (err == nil) || !known || next != want || len(actions) != 0 {
						t.Fatalf("byte %d: enabled=%v CanFire=%v Fire=%v next=%v upstream=%v actions=%v", b, accepted, can, err, next, sm.MustState(), actions)
					}
					for label, node := range nodes {
						active, err := sm.IsInState(label)
						if err != nil || active != model.InState(next, node) {
							t.Fatalf("byte %d: membership %s upstream=%v err=%v", b, label, active, err)
						}
					}
				}
			})
		}
	}
}

func TestPermittedTriggers(t *testing.T) {
	for leaf := range scorePrefixes {
		t.Run(leaf, func(t *testing.T) {
			sm, state := routingAt(t, leaf)
			for value := range 256 {
				b := uint8(value)
				upstream, err := sm.PermittedTriggers(b)
				if err != nil {
					t.Fatal(err)
				}
				want := map[string]bool{}
				for _, name := range upstream {
					want[name.(string)] = true
				}
				names := model.PermittedTriggers(state, b)
				got := map[string]bool{}
				for _, name := range names {
					got[name] = true
				}
				if !maps.Equal(got, want) {
					t.Fatalf("byte %d: names = %q, upstream = %q", b, names, upstream)
				}
				if len(names) != len(got) || !slices.IsSorted(names) {
					t.Fatalf("byte %d: names out of order or repeated: %q", b, names)
				}
			}
		})
	}
	for b, want := range map[uint8][]string{
		2: {"hold", "score"}, 4: {"hold"}, 254: {"hold"}, 255: {"hold"},
	} {
		if got := model.PermittedTriggers(model.StateReview(), b); !slices.Equal(got, want) {
			t.Errorf("review byte %d: names = %q, want %q", b, got, want)
		}
	}
}
