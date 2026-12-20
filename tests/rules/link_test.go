package policy_test

import (
	"encoding/json"
	"slices"
	"testing"

	p "example.org/policy"
	m "example.org/policy/link"
	"github.com/franchb/lean-go-fsm/deadline"
)

func TestOwnedTimer(t *testing.T) {
	rule := p.Handshake.Rule()
	apply := func(d deadline.Snapshot, as []m.Action, now uint64) deadline.Snapshot {
		var labels []p.Action
		for _, a := range as {
			switch a {
			case m.ActionArm():
				labels = append(labels, "arm")
			case m.ActionDisarm():
				labels = append(labels, "disarm")
			default:
				t.Fatal(a)
			}
		}
		next, err := rule.Apply(d, labels, now)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	s, as := m.Start()
	timer := apply(deadline.New("client-7/handshake"), as, 100)
	first, due, ok := timer.Pending()
	if !ok || due != 110 {
		t.Fatal(due)
	}
	s, as = m.Step(s, m.EventPing())
	if len(as) != 0 {
		t.Fatal(as)
	}
	s, as = m.Step(s, m.EventRestart())
	if !slices.Equal(as, []m.Action{m.ActionDisarm(), m.ActionArm()}) {
		t.Fatal(as)
	}
	timer = apply(timer, as, 105)
	type saved struct {
		Control m.State
		Timer   deadline.Snapshot
	}
	raw, err := json.Marshal(saved{s, timer})
	if err != nil {
		t.Fatal(err)
	}
	var restored saved
	if err = json.Unmarshal(raw, &restored); err != nil {
		t.Fatal(err)
	}
	timer = restored.Timer
	second, due, ok := timer.Pending()
	if !ok || first == second || due != 115 {
		t.Fatal(first, second, due)
	}
	if _, _, ok = rule.Deliver(timer, first, 120); ok {
		t.Fatal("stale")
	}
	if _, _, ok = rule.Deliver(timer, second, 114); ok {
		t.Fatal("early")
	}
	timer, e, ok := rule.Deliver(timer, second, 115)
	if !ok || e != "expired" {
		t.Fatal(e)
	}
	end, as := m.Step(restored.Control, m.EventExpired())
	timer = apply(timer, as, 115)
	if end != m.StateClosed() || timer.Active() || m.Enabled(end, m.EventExpired()) {
		t.Fatal(end)
	}
	if _, _, ok = rule.Deliver(timer, second, 120); ok {
		t.Fatal("duplicate")
	}
}
