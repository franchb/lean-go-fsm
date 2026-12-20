package policy_test

import (
	"encoding/json"
	p "example.org/policy"
	m "example.org/policy/shared"
	"slices"
	"testing"
)

func TestReturnToCaller(t *testing.T) {
	setup, _ := m.Step(m.Initial(), m.EventProvision())
	if next, a := m.Step(setup, m.EventCancel()); !m.Enabled(setup, m.EventCancel()) || next != setup || len(a) != 0 {
		t.Fatal(next, a)
	}
	first, a := m.Step(setup, m.EventAdvance())
	if !slices.Equal(a, []m.Action{m.ActionCheck()}) {
		t.Fatal(a)
	}
	second, a := m.Step(m.Initial(), m.EventConnect())
	if first == second || !slices.Equal(a, []m.Action{m.ActionOpen(), m.ActionCheck()}) {
		t.Fatal(second, a)
	}
	for i, s := range []m.State{first, second} {
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		var restored m.State
		if err = json.Unmarshal(raw, &restored); err != nil {
			t.Fatal(err)
		}
		end, log := m.Step(restored, m.EventAccept())
		if end != []m.State{m.StateEnrolled(), m.StateOnline()}[i] || !slices.Equal(log, []m.Action{m.ActionStop(), m.ActionClose(), []m.Action{m.ActionNotify(), m.ActionResume()}[i]}) {
			t.Fatal(i, end, log)
		}
		for _, e := range []m.Event{m.EventCancel(), m.EventReject()} {
			end, log = m.Step(restored, e)
			if end != []m.State{m.StateDenied(), m.StateOffline()}[i] || !slices.Equal(log, []m.Action{m.ActionStop(), m.ActionClose()}) {
				t.Fatal(i, e, end, log)
			}
		}
	}
	bad := p.Shared
	bad.Calls = slices.Clone(bad.Calls)
	bad.Calls[0].Returns = map[p.Outcome]p.Destination{"ok": {Target: "enrolled"}}
	if _, err := bad.Flatten(); err == nil {
		t.Fatal("accepted missing outcome")
	}
}
