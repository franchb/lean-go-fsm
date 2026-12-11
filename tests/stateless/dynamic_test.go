package link_test

import (
	"slices"
	"testing"

	"example.org/link"
	model "example.org/link/triage"
)

func TestDynamicTriage(t *testing.T) {
	nodes := map[string]model.Node{
		"intake": model.NodeIntake(), "triage": model.NodeTriage(), "manual": model.NodeManual(),
		"pipe": model.NodePipe(), "inbox": model.NodeInbox(), "queued": model.NodeQueued(), "escalated": model.NodeEscalated(),
	}
	// Each prefix starts from the real factory's public initial state.
	type leafCase struct {
		name   string
		state  model.State
		prefix []uint8
	}
	leaves := []leafCase{
		{"triage", model.StateTriage(), nil}, {"manual", model.StateManual(), []uint8{0}},
		{"queued", model.StateQueued(), []uint8{32}}, {"escalated", model.StateEscalated(), []uint8{200}},
	}
	for _, start := range leaves {
		for name, input := range map[string]func(uint8) model.Input{"score": model.InputScore, "reset": model.InputReset} {
			t.Run(start.name+"/"+name, func(t *testing.T) {
				for value := range 256 {
					b := uint8(value)
					sm, state := link.Triage(), model.Initial()
					for _, prefix := range start.prefix {
						if err := sm.Fire("score", prefix); err != nil {
							t.Fatal(err)
						}
						state, _ = model.StepTrigger(state, model.InputScore(prefix))
					}
					if state != start.state || sm.MustState() != start.name {
						t.Fatalf("prefix reached %v / %v, want %s", state, sm.MustState(), start.name)
					}
					can, err := sm.CanFire(name, b)
					if err != nil {
						t.Fatal(err)
					}
					public, err := sm.PermittedTriggers(b)
					if err != nil {
						t.Fatal(err)
					}
					names := model.PermittedTriggers(state, b)
					offered := slices.Contains(public, any(name))
					if slices.Contains(names, name) != offered || can != model.EnabledTrigger(state, input(b)) {
						t.Fatalf("byte %d: upstream offered=%v CanFire=%v generated names=%v enabled=%v", b, offered, can, names, model.EnabledTrigger(state, input(b)))
					}
					err = sm.Fire(name, b)
					next, actions := model.StepTrigger(state, input(b))
					if can != (err == nil) || len(actions) != 0 {
						t.Fatalf("byte %d: CanFire=%v Fire=%v actions=%v", b, can, err, actions)
					}
					leaf := sm.MustState().(string)
					if !slices.ContainsFunc(leaves, func(s leafCase) bool { return s.name == leaf && s.state == next }) {
						t.Fatalf("byte %d: upstream leaf=%s generated=%v", b, leaf, next)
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
