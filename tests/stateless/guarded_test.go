package link_test

import (
	"testing"

	"example.org/link"
	model "example.org/link/guarded"
)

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
	// The two score prefixes reach both destinations from the real factory's
	// initial leaf. Each subsequent byte starts with a fresh upstream machine.
	for leaf, prefix := range map[string][]uint8{"review": {}, "fast": {2}, "ordinary": {3}} {
		for name, input := range triggers {
			t.Run(leaf+"/"+name, func(t *testing.T) {
				for value := range 256 {
					sm, state := link.Routing(), model.Initial()
					for _, b := range prefix {
						if err := sm.Fire("score", b); err != nil {
							t.Fatal(err)
						}
						state, _ = model.StepTrigger(state, model.InputScore(b))
					}
					if sm.MustState() != leaf || state != states[leaf] {
						t.Fatalf("prefix reached upstream %v, generated %v", sm.MustState(), state)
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
