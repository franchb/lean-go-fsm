package kiosk_test

import (
	"encoding/json"
	"slices"
	"testing"

	k "example.org/kiosk"
	m "example.org/kiosk/transfer"
)

func TestTransferHistory(t *testing.T) {
	state, start := m.Start()
	if !m.InState(state, m.NodeSending()) || !m.InState(state, m.NodePart()) ||
		!slices.Equal(start, []m.Action{m.ActionConnect(), m.ActionStart(), m.ActionSend()}) {
		t.Fatal(state, start)
	}
	send := func(e m.Event, want ...m.Action) {
		t.Helper()
		if !m.Enabled(state, e) {
			t.Fatal(state, e)
		}
		next, actions := m.Step(state, e)
		if !slices.Equal(actions, want) {
			t.Fatal(state, e, actions, want)
		}
		state = next
	}
	send(m.EventSent(), m.ActionArm())
	send(m.EventCancel()) // nearest explicit stay
	send(m.EventPause(), m.ActionStop(), m.ActionLeave(), m.ActionPauseLog())
	if m.InState(state, m.NodeTransfer()) || !m.InState(state, m.NodePaused()) {
		t.Fatal(state)
	}
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	state = m.Initial()
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatal(err)
	}
	send(m.EventResume(), m.ActionStart(), m.ActionArm())
	if !m.InState(state, m.NodeWaiting()) {
		t.Fatal("lost deep history", state)
	}
	send(m.EventPause(), m.ActionStop(), m.ActionLeave(), m.ActionPauseLog())
	send(m.EventCancel(), m.ActionClose())
	if !m.InState(state, m.NodeCancelled()) || m.InState(state, m.NodeLive()) {
		t.Fatal(state)
	}
}

func TestTransferEachPair(t *testing.T) {
	table, err := k.Transfer.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	ref, err := table.Compile()
	if err != nil {
		t.Fatal(err)
	}
	events := map[k.Event]m.Event{"sent": m.EventSent(), "pause": m.EventPause(), "resume": m.EventResume(), "cancel": m.EventCancel()}
	actions := map[k.Action]m.Action{
		"connect": m.ActionConnect(), "start": m.ActionStart(), "send": m.ActionSend(), "arm": m.ActionArm(),
		"stop": m.ActionStop(), "leave": m.ActionLeave(), "pauseLog": m.ActionPauseLog(), "close": m.ActionClose(),
	}
	states := map[string]m.State{table.Initial: m.Initial()}
	for _, id := range table.States {
		state, ok := states[id]
		if !ok {
			t.Fatal("unreached configuration", id)
		}
		for _, e := range table.Events {
			dst, emitted, handled := ref.Step(id, e)
			next, got := m.Step(state, events[e])
			if m.Enabled(state, events[e]) != handled || !slices.EqualFunc(got, emitted, func(a m.Action, b k.Action) bool { return a == actions[b] }) {
				t.Fatal(id, e, got, emitted)
			}
			if prior, seen := states[dst]; seen && next != prior {
				t.Fatal(id, e, next, prior)
			}
			states[dst] = next
		}
	}
	if len(states) != 9 {
		t.Fatal(states)
	}
}
