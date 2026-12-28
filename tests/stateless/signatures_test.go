package link_test

import (
	"testing"

	"example.org/link"
	m "example.org/link/review"
)

func TestTriggerSignatures(t *testing.T) {
	sm := link.Review()
	s := m.Initial()
	accepted := 0
	for i := range 256 {
		for _, flag := range []bool{false, true} {
			score, ok := m.BindTrigger("score", uint8(i), flag)
			if !ok || score != m.InputScore(uint8(i), flag) || m.TriggerName(score) != "score" {
				t.Fatal(i, flag)
			}
			err := sm.Fire("score", uint8(i), flag)
			next, as := m.StepTrigger(s, score)
			if (err == nil) != m.EnabledTrigger(s, score) || (err == nil) != (i >= 128 && flag) || len(as) > 0 {
				t.Fatal(i, flag, err)
			}
			if err == nil {
				accepted++
				if next != m.StateApproved() || sm.MustState() != "approved" {
					t.Fatal(i, next)
				}
				reset, valid := m.BindTrigger("reset")
				if !valid || reset != m.InputReset() || !m.EnabledTrigger(next, reset) || m.TriggerName(reset) != "reset" {
					t.Fatal("bad reset")
				}
				if err := sm.Fire("reset"); err != nil {
					t.Fatal(err)
				}
				next, _ = m.StepTrigger(next, reset)
			}
			if next != s || sm.MustState() != "waiting" {
				t.Fatal(next)
			}
		}
	}
	if accepted != 128 {
		t.Fatal(accepted)
	}
	// Reject malformed calls before passing their arguments to either dispatcher.
	type scoreByte uint8
	for _, args := range [][]any{
		nil, {uint8(150)}, {uint8(150), 1}, {150, true}, {false, uint8(150)}, {uint8(150), true, 0},
		{nil, true}, {uint8(128), nil}, {scoreByte(128), false}, {uint16(128), true},
	} {
		if _, ok := m.BindTrigger("score", args...); ok {
			t.Fatal("accepted", args)
		}
	}
	if _, ok := m.BindTrigger("reset", uint8(0)); ok {
		t.Fatal("unexpected reset argument")
	}
	if _, ok := m.BindTrigger("unknown"); ok {
		t.Fatal("unknown trigger")
	}
}
