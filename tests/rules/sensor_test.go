package policy_test

import (
	p "example.org/policy"
	m "example.org/policy/sensor"
	"slices"
	"testing"
)

func TestSensor(t *testing.T) {
	states := []m.State{m.StatePeakV0(), m.StatePeakV1(), m.StatePeakV2()}
	inputs := []m.Event{m.EventSampleV0(), m.EventSampleV1(), m.EventSampleV2(), m.EventClearV0()}
	for i, s := range states {
		for j, e := range inputs {
			target, accepted := s, false
			var actions []m.Action
			if j == 3 {
				target, accepted = states[0], true
			} else if j > i {
				target, accepted, actions = states[j], true, []m.Action{m.ActionRecord()}
			}
			next, a := m.Step(s, e)
			if next != target || m.Enabled(s, e) != accepted || !slices.Equal(a, actions) {
				t.Fatal(s, e, next, a)
			}
		}
	}
	bad := p.Sensor
	bad.Rows = slices.Clone(bad.Rows)
	bad.Rows[2].Constant = 3
	if _, err := bad.Table(); err == nil {
		t.Fatal("out of domain")
	}
}
