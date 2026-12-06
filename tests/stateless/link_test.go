package link_test

import (
	"testing"

	"example.org/link"
	model "example.org/link/machine"
	"github.com/qmuntal/stateless"
)

var states = map[string]model.State{
	"offline": model.StateOffline(), "hello": model.StateHello(), "open": model.StateOpen(),
}
var nodes = map[string]model.Node{
	"offline": model.NodeOffline(), "hello": model.NodeHello(), "open": model.NodeOpen(),
	"session": model.NodeSession(), "negotiating": model.NodeNegotiating(), "connected": model.NodeConnected(),
}
var events = map[string]model.Event{
	"connect": model.EventConnect(), "disconnect": model.EventDisconnect(), "reset": model.EventReset(),
	"ready": model.EventReady(), "retry": model.EventRetry(), "recover": model.EventRecover(),
}

func compareState(t *testing.T, sm *stateless.StateMachine, got model.State) {
	t.Helper()
	state, err := sm.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	want, known := states[state.(string)]
	if !known || got != want {
		t.Fatalf("state = %v, upstream = %v", got, state)
	}
	for name, node := range nodes {
		active, err := sm.IsInState(name)
		if err != nil || model.InState(got, node) != active {
			t.Fatalf("membership of %s in %v: upstream %v, %v", name, got, active, err)
		}
	}
}

// Enter each leaf through the real factory, then compare every trigger with upstream.
func TestImportedHierarchy(t *testing.T) {
	for leaf, prefix := range map[string][]string{"offline": {}, "hello": {"connect"}, "open": {"connect", "ready"}} {
		for name, event := range events {
			t.Run(leaf+"/"+name, func(t *testing.T) {
				sm, state := link.NewLink(), model.Initial()
				for _, e := range prefix {
					if err := sm.Fire(e); err != nil {
						t.Fatal(err)
					}
					state, _ = model.Step(state, events[e])
				}
				if state != states[leaf] {
					t.Fatalf("prefix reached %v, want %s", state, leaf)
				}
				compareState(t, sm, state)
				can, err := sm.CanFire(name)
				if err != nil || model.Enabled(state, event) != can {
					t.Fatalf("Enabled = %v, CanFire = %v, %v", model.Enabled(state, event), can, err)
				}
				err = sm.Fire(name)
				if (err == nil) != can {
					t.Fatalf("CanFire = %v but Fire returned %v", can, err)
				}
				next, actions := model.Step(state, event)
				if len(actions) != 0 {
					t.Fatalf("unexpected actions %v", actions)
				}
				compareState(t, sm, next)
			})
		}
	}
}

func TestCompositeEntryAndExplicitRecovery(t *testing.T) {
	sm, state := link.NewLink(), model.Initial()
	for _, step := range []struct{ event, leaf string }{
		{"connect", "hello"}, // connected → negotiating → hello
		{"disconnect", "offline"},
		{"recover", "open"}, // bypass connected's initial child
		{"retry", "hello"},  // enter negotiating directly
	} {
		if err := sm.Fire(step.event); err != nil {
			t.Fatal(err)
		}
		state, _ = model.Step(state, events[step.event])
		if state != states[step.leaf] {
			t.Fatalf("%s reached %v, want %s", step.event, state, step.leaf)
		}
		compareState(t, sm, state)
	}
}
