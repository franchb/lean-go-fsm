package link_test

import (
	"slices"
	"testing"

	"example.org/link"
	m "example.org/link/pulse"
)

func TestGuardedReentry(t *testing.T) {
	for i := range 256 {
		var log []string
		sm := link.Pulse(func(label string) { log = append(log, label) })
		input := m.Input{Field0: uint8(i)}
		err := sm.Fire("repeat", uint8(i))
		state, actions := m.StepTrigger(m.Initial(), input)
		var got []string
		for _, a := range actions {
			switch a {
			case m.ActionRecord():
				got = append(got, "record")
			case m.ActionStop():
				got = append(got, "stop")
			case m.ActionStart():
				got = append(got, "start")
			default:
				t.Fatal(a)
			}
		}
		if !slices.Equal(log, got) || state != m.Initial() || m.EnabledTrigger(m.Initial(), input) != (err == nil) {
			t.Fatal(i, log, got, err)
		}
	}
}
