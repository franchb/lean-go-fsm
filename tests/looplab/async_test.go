package door_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"example.org/door"
	m "example.org/door/job"
	"github.com/looplab/fsm"
)

func TestAsyncLeave(t *testing.T) {
	var log []string
	upstream := door.NewJob(func(label string) { log = append(log, label) })
	state := m.Initial()
	check := func(actions []m.Action) {
		t.Helper()
		var got []string
		for _, a := range actions {
			got = append(got, strings.ToLower(strings.TrimPrefix(a.String(), "LooplabNewJob.Action.")))
		}
		if !slices.Equal(got, log) || strings.ToLower(strings.TrimPrefix(m.Current(state).String(), "LooplabNewJob.State.")) != upstream.Current() {
			t.Fatal(state, upstream.Current(), log, got)
		}
		log = nil
	}
	ctx := context.Background()
	var actions []m.Action
	var noop fsm.NoTransitionError
	if err := upstream.Event(ctx, "ping"); !errors.As(err, &noop) {
		t.Fatal(err)
	}
	state, actions = m.Step(state, m.EventPing())
	check(actions)
	for _, test := range []struct {
		name  string
		event m.Event
	}{{"run", m.EventRun()}, {"stop", m.EventStop()}} {
		var async fsm.AsyncError
		if err := upstream.Event(ctx, test.name); !errors.As(err, &async) {
			t.Fatal(err)
		}
		state, actions = m.Step(state, test.event)
		if !m.Pending(state) || m.Current(state) != m.StateReady() {
			t.Fatal(state)
		}
		check(actions)
		saved, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		state = m.Initial()
		if err = json.Unmarshal(saved, &state); err != nil {
			t.Fatal(err)
		}
		var busy fsm.InTransitionError
		if err = upstream.Event(ctx, "ping"); !errors.As(err, &busy) || m.Enabled(state, m.EventPing()) {
			t.Fatal(err)
		}
		state, actions = m.Step(state, m.EventPing())
		check(actions)
		if err = upstream.Transition(); err != nil {
			t.Fatal(err)
		}
		var ok bool
		state, actions, ok = m.Complete(state)
		if !ok || m.Pending(state) {
			t.Fatal(state)
		}
		check(actions)
		var missing fsm.NotInTransitionError
		if err = upstream.Transition(); !errors.As(err, &missing) {
			t.Fatal(err)
		}
		state, actions, ok = m.Complete(state)
		if ok {
			t.Fatal("duplicate completion")
		}
		check(actions)
		if err = upstream.Event(ctx, "reset"); err != nil {
			t.Fatal(err)
		}
		state, actions = m.Step(state, m.EventReset())
		check(actions)
	}
}
