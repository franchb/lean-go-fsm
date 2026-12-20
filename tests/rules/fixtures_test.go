package policy_test

import (
	"encoding/json"
	"errors"
	"os"
	"testing"

	p "example.org/policy"
	"example.org/policy/audit"
	m "example.org/policy/orders"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestMonitorFixtures(t *testing.T) {
	b, err := os.ReadFile("monitor-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var suite gotable.MonitorSuite
	if err = json.Unmarshal(b, &suite); err != nil {
		t.Fatal(err)
	}
	if suite.Machine != "Orders" || suite.Schema != "lean-go-fsm/monitor-fixtures/v1" || len(suite.Cases) == 0 {
		t.Fatal(suite)
	}
	ready := map[bool]bool{}
	events := map[string]m.Event{"ship": m.EventShip(), "newOrder": m.EventNewOrder(), "cancel": m.EventCancel(), "confirmPayment": m.EventConfirmPayment()}
	states := map[m.State]string{m.StateAwaiting(): "awaiting", m.StateReady(): "ready", m.StateDone(): "done"}
	run := func(prefix []string, event string) (gotable.Memory, gotable.Observation, gotable.Memory, error) {
		live, err := audit.NewMonitorPair("awaiting", nil)
		if err != nil {
			t.Fatal(err)
		}
		s := m.Initial()
		apply := func(e string) gotable.Observation {
			code, ok := events[e]
			if !ok {
				t.Fatal(e)
			}
			next, a := m.Step(s, code)
			o := gotable.Observation{Event: e, Handled: m.Enabled(s, code), State: states[next], Actions: []string{}}
			for _, v := range a {
				if v != m.ActionDispatch() {
					t.Fatal(v)
				}
				o.Actions = append(o.Actions, "dispatch")
			}
			if err := live.Observe(o); err != nil {
				t.Fatal(err)
			}
			s = next
			return o
		}
		for _, e := range prefix {
			apply(e)
		}
		raw, err := live.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		live, err = audit.ResumeMonitorPair(raw, uint64(len(prefix)))
		if err != nil {
			t.Fatal(err)
		}
		before := live.Memory()
		o := apply(event)
		return before, o, live.Memory(), nil
	}
	if err = suite.Check(run); err != nil {
		t.Fatal(err)
	}
	for _, c := range suite.Cases {
		if c.Before.State == "ready" && c.Expected.Event == "ship" {
			ready[c.Before.Progress[1].Pending] = true
		}
	}
	if len(ready) != 2 {
		t.Fatal("missed distinct ready histories", ready)
	}
	if err = suite.Check(func(prefix []string, event string) (gotable.Memory, gotable.Observation, gotable.Memory, error) {
		before, o, after, err := run(prefix, event)
		if before.State == "ready" {
			before.Progress[1].Pending = false
		}
		return before, o, after, err
	}); !errors.Is(err, gotable.ErrDiverged) {
		t.Fatal("lost progress undetected", err)
	}
	small := p.Orders
	small.FixtureLimit = 1
	if s, err := small.MonitorFixtures(); err == nil || len(s.Cases) != 0 {
		t.Fatal("partial suite")
	}
}
