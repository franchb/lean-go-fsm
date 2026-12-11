package door_test

import (
	"slices"
	"strings"
	"testing"

	"example.org/door"
	m "example.org/door/hookmachine"
)

func TestImportedNotifications(t *testing.T) {
	type observation struct {
		event string
		input m.Event
		to    m.State
		want  []m.Action
	}
	var trace []string
	upstream := door.NewGate(func(id string) { trace = append(trace, id) })
	state := m.Initial()
	for _, row := range []observation{
		{"tap", m.EventTap(), m.StateLocked(), nil},
		{"open", m.EventOpen(), m.StateUnlocked(), []m.Action{m.ActionBeforeOpen(), m.ActionBeforeAny(), m.ActionLeaveLocked(), m.ActionLeaveAny(), m.ActionEnterUnlocked(), m.ActionEnterAny(), m.ActionAfterOpen(), m.ActionAfterAny()}},
		{"tap", m.EventTap(), m.StateUnlocked(), []m.Action{m.ActionBeforeTap(), m.ActionBeforeAny(), m.ActionAfterTap(), m.ActionAfterAny()}},
		{"open", m.EventOpen(), m.StateUnlocked(), nil},
	} {
		trace = nil
		can := upstream.Can(row.event)
		err := upstream.Event(t.Context(), row.event)
		checkUpstreamError(t, err, can, state == row.to)
		next, actions := m.Step(state, row.input)
		if next != row.to || m.Enabled(state, row.input) != can || !slices.Equal(actions, row.want) {
			t.Fatalf("%s on %v = %v, %v", row.event, state, next, actions)
		}
		if !slices.EqualFunc(trace, actions, func(id string, a m.Action) bool {
			return a.String() == "LooplabNewGate.Action."+strings.ToUpper(id[:1])+id[1:]
		}) {
			t.Fatalf("%s: looplab trace %v differs from %v", row.event, trace, actions)
		}
		state = next
	}
}
