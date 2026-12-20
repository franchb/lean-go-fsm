package policy_test

import (
	"bytes"
	"errors"
	"testing"

	"example.org/policy/audit"
	m "example.org/policy/orders"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestLiveAndReplay(t *testing.T) {
	live, err := audit.NewMonitor("awaiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := m.Start()
	states := map[m.State]string{m.StateAwaiting(): "awaiting", m.StateReady(): "ready", m.StateDone(): "done"}
	events := map[m.Event]string{m.EventShip(): "ship", m.EventNewOrder(): "newOrder", m.EventConfirmPayment(): "confirmPayment"}
	var stream []gotable.Observation
	var checkpoint []byte
	for i, e := range []m.Event{m.EventConfirmPayment(), m.EventNewOrder(), m.EventShip(), m.EventNewOrder(), m.EventShip(), m.EventConfirmPayment(), m.EventShip()} {
		next, actions := m.Step(s, e)
		o := gotable.Observation{Event: events[e], Handled: m.Enabled(s, e), State: states[next]}
		for _, a := range actions {
			if a != m.ActionDispatch() {
				t.Fatal(a)
			}
			o.Actions = append(o.Actions, "dispatch")
		}
		if err := live.Observe(o); err != nil {
			t.Fatal(i, err)
		}
		stream = append(stream, o)
		if i == 1 {
			checkpoint, err = live.Checkpoint()
			if err != nil {
				t.Fatal(err)
			}
		}
		s = next
	}
	resumed, err := audit.ResumeMonitor(checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := audit.NewMonitor("awaiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := replay.Replay(stream); err != nil {
		t.Fatal(err)
	}
	if err := resumed.Replay(stream[2:]); err != nil {
		t.Fatal(err)
	}
	want, _ := live.Checkpoint()
	for _, mon := range []*gotable.Monitor{resumed, replay} {
		got, err := mon.Checkpoint()
		if err != nil || !bytes.Equal(got, want) {
			t.Fatal(string(got), err)
		}
	}
}

func TestObservedViolations(t *testing.T) {
	live, err := audit.NewMonitor("awaiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	before, _ := live.Checkpoint()
	pay := gotable.Observation{Event: "confirmPayment", Handled: true, State: "ready", Actions: []string{"dispatch"}}
	if err := live.Observe(pay); !errors.Is(err, gotable.ErrProperty) {
		t.Fatal(err)
	}
	after, _ := live.Checkpoint()
	if !bytes.Equal(before, after) {
		t.Fatal("failure advanced monitor")
	}
	pay.Actions = nil
	ship := gotable.Observation{Event: "ship", Handled: true, State: "done", Actions: []string{"dispatch", "dispatch"}}
	if err := live.Replay([]gotable.Observation{pay, ship}); !errors.Is(err, gotable.ErrProperty) {
		t.Fatal(err)
	}
	ship.Actions = nil
	if err := live.Observe(ship); !errors.Is(err, gotable.ErrDiverged) {
		t.Fatal(err)
	}
	ship.Actions = []string{"dispatch"}
	if err := live.Observe(ship); err != nil {
		t.Fatal(err)
	}
	if _, err := audit.ResumeMonitor(bytes.Replace(before, []byte("awaiting"), []byte("ready"), 1)); !errors.Is(err, gotable.ErrCheckpoint) {
		t.Fatal(err)
	}
}

func TestOutstandingProgress(t *testing.T) {
	m, err := audit.NewProgressMonitor("awaiting", nil)
	if err != nil {
		t.Fatal(err)
	}
	pay := gotable.Observation{Event: "confirmPayment", Handled: true, State: "ready"}
	ship := gotable.Observation{Event: "ship", Handled: true, State: "done", Actions: []string{"dispatch"}}
	reset := gotable.Observation{Event: "newOrder", Handled: true, State: "awaiting"}
	miss := gotable.Observation{Event: "newOrder", State: "ready"}
	if err = m.Replay([]gotable.Observation{pay, ship, reset, pay, miss}); err != nil {
		t.Fatal(err)
	}
	saved, err := m.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	restored, err := audit.ResumeProgressMonitor(saved)
	if err != nil {
		t.Fatal(err)
	}
	status := restored.Status()
	if !status[0].Pending || status[0].Remaining != 1 || !status[1].Pending || status[1].Bounded {
		t.Fatal(status)
	}
	if err = restored.Observe(pay); !errors.Is(err, gotable.ErrDiverged) {
		t.Fatal(err)
	}
	if err = restored.Observe(ship); err != nil {
		t.Fatal(err)
	}
	if err = m.Observe(ship); err != nil {
		t.Fatal(err)
	}
	a, _ := m.Checkpoint()
	b, _ := restored.Checkpoint()
	if !bytes.Equal(a, b) || restored.Status()[0].Pending || restored.Status()[1].Pending {
		t.Fatal(string(b))
	}
}
