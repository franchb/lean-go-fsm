package policy_test

import (
	"encoding/json"
	"slices"
	"testing"

	m "example.org/policy/attempts"
)

func TestInterleavedReplies(t *testing.T) {
	s, _ := m.Start()
	check := func(e m.Event, ok bool, want ...m.Action) {
		t.Helper()
		if m.Enabled(s, e) != ok {
			t.Fatal(s, e)
		}
		next, actions := m.Step(s, e)
		if !slices.Equal(actions, want) || (!ok && s != next) {
			t.Fatal(s, e, next, actions)
		}
		s = next
	}
	check(m.EventRequestA(), true, m.ActionSendA())
	check(m.EventReplyB(), false)
	check(m.EventRequestB(), true, m.ActionSendB())
	check(m.EventRequestA(), false)
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	s = m.Initial()
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	check(m.EventReplyB(), true, m.ActionCompleteB())
	check(m.EventReplyB(), false)
	check(m.EventRequestB(), false)
	check(m.EventReplyA(), true, m.ActionCompleteA())
	check(m.EventReplyA(), false)
	s = m.Initial()
	check(m.EventRequestA(), true, m.ActionSendA())
	check(m.EventCancelA(), true)
	check(m.EventRequestB(), true, m.ActionSendB())
	check(m.EventReplyA(), false)
	check(m.EventReplyB(), true, m.ActionCompleteB())
}
