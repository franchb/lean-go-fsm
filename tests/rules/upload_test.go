package policy_test

import (
	"encoding/json"
	"slices"
	"testing"

	m "example.org/policy/upload"
)

func TestGuardedHistory(t *testing.T) {
	s, _ := m.Start()
	check := func(e m.Event, ok bool, want ...m.Action) {
		t.Helper()
		if m.Enabled(s, e) != ok {
			t.Fatal(s, e)
		}
		dst, as := m.Step(s, e)
		if (!ok && dst != s) || !slices.Equal(as, want) {
			t.Fatal(s, e, dst, as)
		}
		s = dst
	}
	if !m.InState(s, m.NodeIdle()) {
		t.Fatal("unexpected initial leaf", s)
	}
	check(m.EventAckV1V2(), true, m.ActionReview())
	check(m.EventBeginV1V2(), true, m.ActionStart())
	if !m.InState(s, m.NodeSending()) {
		t.Fatal("begin did not enter sending")
	}
	check(m.EventAckV1V1(), false)
	check(m.EventAckV2V2(), true, m.ActionReview())
	check(m.EventPauseV0V0(), true, m.ActionStop())
	if !m.InState(s, m.NodePaused()) || m.InState(s, m.NodeSession()) {
		t.Fatal("history is not active membership", s)
	}
	check(m.EventAckV1V2(), false)
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	s = m.Initial()
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	check(m.EventResumeV0V0(), true, m.ActionStart())
	if !m.InState(s, m.NodeSending()) || !m.InState(s, m.NodeSession()) {
		t.Fatal(s)
	}
	check(m.EventAckV1V2(), true, m.ActionCommit())
	check(m.EventAckV1V1(), false)
}
