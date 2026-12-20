package link_test

import (
	"example.org/link"
	m "example.org/link/heartbeat"
	"slices"
	"strings"
	"testing"
)

func TestInternalActions(t *testing.T) {
	for _, waiting := range []bool{false, true} {
		for i := range 256 {
			var log []string
			sm := link.Heartbeat(func(v string) { log = append(log, v) })
			s := m.Initial()
			if waiting {
				if err := sm.Fire("wait", uint8(0)); err != nil {
					t.Fatal(err)
				}
				s, _ = m.StepTrigger(s, m.InputWait(0))
			}
			log = nil
			before := sm.MustState()
			b := uint8(i)
			input := m.InputBeat(b)
			allowed, err := sm.CanFire("beat", b)
			if err != nil || allowed != m.EnabledTrigger(s, input) {
				t.Fatal(i, err)
			}
			err = sm.Fire("beat", b)
			next, a := m.StepTrigger(s, input)
			if (err == nil) != allowed || sm.MustState() != before || next != s || !m.InState(next, m.NodeSession()) {
				t.Fatal(waiting, i, err)
			}
			var got []string
			for _, effect := range a {
				got = append(got, strings.ToLower(strings.TrimPrefix(effect.String(), "StatelessHeartbeat.Action.")))
			}
			if !slices.Equal(got, log) {
				t.Fatalf("waiting=%t byte=%d got %v upstream %v", waiting, i, got, log)
			}
		}
	}
}
