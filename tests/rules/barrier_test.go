package policy_test

import (
	p "example.org/policy"
	m "example.org/policy/barrier"
	"slices"
	"testing"
)

func TestSparseBarrier(t *testing.T) {
	tab, err := p.BarrierTable()
	if err != nil || len(tab.States) != 2 {
		t.Fatal(err, tab.States)
	}
	s, log := m.Start()
	if len(log) != 0 {
		t.Fatal(log)
	}
	dst, actions := m.Step(s, m.EventFinish())
	if s == dst || len(actions) != 10 || actions[9] != m.ActionJoined() {
		t.Fatal(dst, actions)
	}
	for _, action := range actions[:9] {
		if action != m.ActionVisit() {
			t.Fatal(action)
		}
	}
	for _, src := range []m.State{s, dst} {
		for _, e := range []m.Event{m.EventFinish(), m.EventMiss()} {
			next, actions := m.Step(src, e)
			expected := src == s && e == m.EventFinish()
			if m.Enabled(src, e) != expected || (!expected && (src != next || len(actions) > 0)) {
				t.Fatal(src, e, actions)
			}
		}
	}
	c := p.Barrier(true)
	if _, err = c.Table(); err == nil {
		t.Fatal("silently truncated")
	}
	c.ReachableLimit = 3
	conflict, err := c.Table()
	if err != nil || len(conflict.States) != 3 {
		t.Fatal(err, conflict.States)
	}
	ref, err := conflict.Compile()
	if err != nil {
		t.Fatal(err)
	}
	mid, first, ok := ref.Step(conflict.Initial, "finish")
	if !ok || len(first) != 8 || slices.Contains(first, "joined") {
		t.Fatal(first)
	}
	_, last, ok := ref.Step(mid, "finish")
	if !ok || !slices.Equal(last, []string{"visit", "joined"}) {
		t.Fatal(last)
	}
}
