package policy_test

import (
	"slices"
	"testing"

	m "example.org/policy/jobs"
)

func TestParallel(t *testing.T) {
	start, _ := m.Start()
	finished, log := m.Step(start, m.EventFlush())
	if !slices.Equal(log, []m.Action{m.ActionLeft(), m.ActionRight(), m.ActionAudit(), m.ActionJoined()}) {
		t.Fatal(log)
	}
	middle, log := m.Step(start, m.EventTick())
	if !slices.Equal(log, []m.Action{m.ActionLeft(), m.ActionAudit()}) || middle == finished {
		t.Fatal(middle, log)
	}
	end, log := m.Step(middle, m.EventTick())
	if end != finished || !slices.Equal(log, []m.Action{m.ActionRight(), m.ActionJoined()}) {
		t.Fatal(end, log)
	}
	for _, e := range []m.Event{m.EventTick(), m.EventFlush()} {
		if next, a := m.Step(end, e); next != end || len(a) != 0 || m.Enabled(end, e) {
			t.Fatal(next, a)
		}
	}
}
