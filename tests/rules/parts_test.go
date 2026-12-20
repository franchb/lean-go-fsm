package policy_test

import (
	m "example.org/policy/parts"
	"slices"
	"testing"
)

func TestPartAndAttempt(t *testing.T) {
	states := []m.State{m.StateWaitingV1V1(), m.StateWaitingV2V2()}
	inputs := []m.Event{m.EventAckV1V1(), m.EventAckV1V2(), m.EventAckV2V1(), m.EventAckV2V2(), m.EventRetryV2V2()}
	for i, s := range states {
		for j, e := range inputs {
			next, actions := m.Step(s, e)
			var want []m.Action
			dst, ok := s, false
			if j == 4 {
				dst, ok = states[1], true
			} else if j/2 == i && j%2 == i {
				ok = true
				want = []m.Action{m.ActionCommit()}
			}
			if next != dst || m.Enabled(s, e) != ok || !slices.Equal(actions, want) {
				t.Fatal(s, e, next, actions)
			}
		}
	}
}
