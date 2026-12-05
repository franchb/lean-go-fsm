package approval_test

import (
	"fmt"
	"strings"
	"testing"

	"example.org/approval"
	model "example.org/approval/machine"
)

func TestGuardBoundary(t *testing.T) {
	for _, score := range []uint8{69, 70, 71} {
		t.Run(fmt.Sprint(score), func(t *testing.T) {
			got := approval.Submit(score)
			state, data, actions := model.StepInput(model.Initial(), model.Data{Branch: model.EventIgnore()}, model.Input{Score: score})
			if len(actions) != 1 {
				t.Fatalf("score=%d: generated actions %v, want one output", score, actions)
			}
			want := approval.Decision{
				Branch: strings.TrimPrefix(data.Branch.String(), "Approval.Event."),
				State:  strings.TrimPrefix(state.String(), "Approval.State."),
				Output: strings.TrimPrefix(actions[0].String(), "Approval.Action."),
			}
			if got != want {
				t.Fatalf("score=%d: Go handler %+v, Lean model %+v", score, got, want)
			}
		})
	}
}
