package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	rollout "github.com/franchb/lean-go-fsm/examples/rollout/machine"
)

func TestRolloutRestoresBothObservations(t *testing.T) {
	containersUp, targetUp := rollout.EventContainersReady(), rollout.EventTargetHealthy()
	containersDown, targetDown := rollout.EventContainersNotReady(), rollout.EventTargetUnhealthy()
	containerChange, targetChange := rollout.ActionContainersChanged(), rollout.ActionTargetChanged()
	for _, tc := range []struct {
		name                      string
		first, second             rollout.Event
		partial                   rollout.State
		firstAction, secondAction rollout.Action
	}{
		{"containers first", containersUp, targetUp, rollout.StateContainersOnly(), containerChange, targetChange},
		{"target first", targetUp, containersUp, rollout.StateTargetOnly(), targetChange, containerChange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initial := rollout.Initial()
			if initial != rollout.StateNeitherReady() || rollout.InState(initial, rollout.NodeBothReady()) {
				t.Fatal(initial)
			}
			partial, actions := rollout.Step(initial, tc.first)
			if partial != tc.partial || !slices.Equal(actions, []rollout.Action{tc.firstAction}) || rollout.InState(partial, rollout.NodeBothReady()) {
				t.Fatalf("first observation: %v %v", partial, actions)
			}
			b, err := json.Marshal(partial)
			if err != nil {
				t.Fatal(err)
			}
			var restored rollout.State
			if err := json.Unmarshal(b, &restored); err != nil || restored != partial {
				t.Fatalf("restore %s: %v, %v", b, restored, err)
			}
			if s, out := rollout.Step(restored, tc.first); s != partial || len(out) != 0 {
				t.Fatalf("duplicate observation: %v %v", s, out)
			}
			both, actions := rollout.Step(restored, tc.second)
			if !rollout.InState(both, rollout.NodeBothReady()) || !slices.Equal(actions, []rollout.Action{tc.secondAction}) {
				t.Fatalf("second observation: %v %v", both, actions)
			}
			for _, loss := range []struct {
				event  rollout.Event
				state  rollout.State
				action rollout.Action
			}{
				{containersDown, rollout.StateTargetOnly(), containerChange},
				{targetDown, rollout.StateContainersOnly(), targetChange},
			} {
				s, out := rollout.Step(both, loss.event)
				if s != loss.state || rollout.InState(s, rollout.NodeBothReady()) || !slices.Equal(out, []rollout.Action{loss.action}) {
					t.Fatalf("revocation %v: %v %v", loss.event, s, out)
				}
			}
		})
	}
}
