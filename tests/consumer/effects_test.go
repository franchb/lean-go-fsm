package consumer_test

import (
	"slices"
	"testing"

	m "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// Existing consumers can still pass these exact function types to their runners.
var (
	_ func(m.State, m.Event) (m.State, []m.Action)                 = m.Step
	_ func(m.State, m.Data, m.Input) (m.State, m.Data, []m.Action) = m.StepInput
)

func TestStepEffectsAgreesWithStepInput(t *testing.T) {
	var data m.Data
	state, initial := m.StartEffects(data)
	legacy, actions := m.Start()
	if state != legacy || len(initial) != 0 || len(actions) != 0 {
		t.Fatalf("unexpected startup: %v %v / %v %v", state, initial, legacy, actions)
	}
	part := m.Data{Part: 42}
	seven := m.Data{Part: 42, Attempt: 7}
	eight := m.Data{Part: 42, Attempt: 8}
	for _, tc := range []struct {
		input m.Input
		want  []m.Effect
	}{
		{m.InputBegin(42), []m.Effect{{Kind: m.ActionSendPart(), Payload: part}}},
		{m.InputSent(7), []m.Effect{{Kind: m.ActionArmTimer(), Payload: seven}}},
		{m.InputPause(), []m.Effect{{Kind: m.ActionCancelTimer(), Payload: seven}}},
		{m.InputResume(8), []m.Effect{{Kind: m.ActionArmTimer(), Payload: eight}}},
		{m.InputTimeout(7), nil},
		{m.InputAck(42, 8), []m.Effect{{Kind: m.ActionCancelTimer(), Payload: eight}, {Kind: m.ActionCommit(), Payload: eight}}},
	} {
		next, after, effects := m.StepEffects(state, data, tc.input)
		oldNext, oldAfter, oldActions := m.StepInput(state, data, tc.input)
		if next != oldNext || after != oldAfter || !slices.Equal(effects, tc.want) || len(effects) != len(oldActions) {
			t.Fatalf("%v: StepEffects = %v %+v %+v, StepInput = %v %+v %v", tc.input, next, after, effects, oldNext, oldAfter, oldActions)
		}
		for i, effect := range effects {
			if effect.Kind != oldActions[i] {
				t.Fatalf("%v: effect %d has kind %v, want %v", tc.input, i, effect.Kind, oldActions[i])
			}
		}
		state, data = next, after
	}
}
