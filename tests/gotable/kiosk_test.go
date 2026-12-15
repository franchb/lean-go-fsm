package kiosk_test

import (
	k "example.org/kiosk"
	m "example.org/kiosk/machine"
	"slices"
	"testing"
)

func TestGeneratedTable(t *testing.T) {
	ref, err := k.Kiosk.Compile()
	if err != nil {
		t.Fatal(err)
	}
	states := map[k.State]m.State{k.Locked: m.StateLocked(), k.Ready: m.StateReady(), k.Open: m.StateOpen()}
	events := map[k.Event]m.Event{k.Coin: m.EventCoin(), k.Push: m.EventPush(), k.Reset: m.EventReset(), k.Unknown: m.EventUnknown()}
	actions := map[k.Action]m.Action{k.Light: m.ActionLight(), k.Unlock: m.ActionUnlock(), k.Lock: m.ActionLock(), k.Audit: m.ActionAudit()}
	equal := func(got []m.Action, want []k.Action) bool {
		return slices.EqualFunc(got, want, func(a m.Action, b k.Action) bool { return actions[b] == a })
	}
	initial, startup := ref.Start()
	got, log := m.Start()
	if m.Initial() != states[initial] || got != m.Initial() || !equal(log, startup) {
		t.Fatal(got, log)
	}
	for _, s := range k.Kiosk.States {
		var enabled []m.Event
		for _, e := range k.Kiosk.Events {
			dst, effects, ok := ref.Step(s, e)
			next, emitted := m.Step(states[s], events[e])
			if next != states[dst] || m.Enabled(states[s], events[e]) != ok || !equal(emitted, effects) {
				t.Fatal(s, e, next, emitted)
			}
			if ok {
				enabled = append(enabled, events[e])
			}
		}
		if !slices.Equal(enabled, m.EnabledEvents(states[s])) {
			t.Fatal(s, enabled)
		}
	}
}
