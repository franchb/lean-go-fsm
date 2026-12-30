package attempt_test

import (
	"os"
	"slices"
	"testing"

	m "example.org/guard-timers/machine"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestUploadAttempt(t *testing.T) {
	raw, err := os.ReadFile("chart.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	workflow, startup, err := gotable.StartTimedChart(doc, "upload-3", 100)
	if err != nil {
		t.Fatal(err)
	}
	state, calls := m.Start()
	if state != m.StateSendingV1V1() || workflow.State() != "sendingV1V1" ||
		!slices.Equal(calls, []m.Action{m.ActionArm()}) || !slices.Equal(startup, []string{"arm"}) {
		t.Fatal(state, calls, workflow.State(), startup)
	}
	const timeout = "timeoutV0V0"
	first, due, ok := workflow.Pending(timeout)
	if !ok || due != 110 {
		t.Fatal(first, due)
	}
	for _, tc := range []struct {
		event   m.Event
		label   string
		now     uint64
		handled bool
		want    []m.Action
		labels  []string
	}{
		{m.EventAckV1V2(), "ackV1V2", 101, false, nil, nil}, // explicit refusal blocks the parent
		{m.EventAckV1V1(), "ackV1V1", 102, true, []m.Action{m.ActionRecord()}, []string{"record"}},
		{m.EventRetryV1V1(), "retryV1V1", 105, true, []m.Action{m.ActionCancel(), m.ActionArm()}, []string{"cancel", "arm"}},
	} {
		next, got := m.Step(state, tc.event)
		d, err := workflow.Dispatch(tc.label, tc.now)
		if err != nil || next != state || d.State != "sendingV1V1" || d.Handled != tc.handled ||
			m.Enabled(state, tc.event) != tc.handled || !slices.Equal(got, tc.want) || !slices.Equal(d.Actions, tc.labels) {
			t.Fatal(tc.label, next, got, d, err)
		}
		if token, at, ok := workflow.Pending(timeout); tc.now < 105 && (!ok || token != first || at != due) {
			t.Fatal("refusal or stay replaced timer", token, at)
		}
	}
	checkpoint, err := workflow.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	workflow, err = gotable.RestoreTimedChart(doc, "upload-3", checkpoint)
	if err != nil {
		t.Fatal(err)
	}
	second, due, ok := workflow.Pending(timeout)
	if !ok || second.Owner != first.Owner || second.Activation != first.Activation+1 || due != 115 {
		t.Fatal(first, second, due)
	}
	if d, err := workflow.Dispatch(timeout, 106); err != nil || d.Handled || len(d.Actions) != 0 {
		t.Fatal("ordinary input bypassed token", d, err)
	}
	for _, early := range []bool{false, true} {
		token, now := first, uint64(110)
		if early {
			token, now = second, due-1
		}
		d, err := workflow.Deliver(token, now)
		if err != nil || d.Handled || len(d.Actions) != 0 || d.State != "sendingV1V1" {
			t.Fatal(token, now, d, err)
		}
		if current, at, ok := workflow.Pending(timeout); !ok || current != second || at != due {
			t.Fatal("callback changed live activation", current, at)
		}
	}

	end, calls := m.Step(state, m.EventTimeoutV0V0())
	d, err := workflow.Deliver(second, due)
	if err != nil || !d.Handled || d.State != "expiredV1V1" || !slices.Equal(d.Actions, []string{"cancel", "notify"}) ||
		end != m.StateExpiredV1V1() || !slices.Equal(calls, []m.Action{m.ActionCancel(), m.ActionNotify()}) ||
		m.InState(end, m.NodeSession()) || m.Enabled(end, m.EventTimeoutV0V0()) {
		t.Fatal(end, calls, d, err)
	}
	if _, _, ok := workflow.Pending(timeout); ok {
		t.Fatal("still pending after exit")
	}
	if d, err := workflow.Deliver(second, due); err != nil || d.Handled || len(d.Actions) != 0 || d.State != "expiredV1V1" {
		t.Fatal("duplicate", d, err)
	}
}
