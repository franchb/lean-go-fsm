package policy_test

import (
	"encoding/json"
	"slices"
	"testing"

	"example.org/policy/trace"
	m "example.org/policy/upload"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestGuardReports(t *testing.T) {
	start, _ := m.Start()
	sending, _ := m.Step(start, m.EventBeginV1V2())
	paused, _ := m.Step(sending, m.EventPauseV0V0())
	raw, err := json.Marshal(paused)
	if err != nil {
		t.Fatal(err)
	}
	var saved m.State
	if err = json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}
	resumed, _ := m.Step(saved, m.EventResumeV0V0())
	for _, s := range []m.State{start, sending, paused, resumed} {
		for _, e := range []m.Event{m.EventBeginV1V2(), m.EventAckV1V1(), m.EventAckV1V2(), m.EventAckV2V2(), m.EventPauseV0V0(), m.EventResumeV0V0()} {
			exp := trace.Explain(s, e)
			dst, a := m.Step(s, e)
			if exp.State != dst || !slices.Equal(exp.Actions, a) || exp.Handled != m.Enabled(s, e) || exp.Handled != (exp.Report.Disposition == gotable.GuardHandled) || len(exp.Report.Visited) == 0 {
				t.Fatal(s, e, exp)
			}
		}
	}
	for _, s := range []m.State{sending, resumed} {
		blocked := trace.Explain(s, m.EventAckV1V1()).Report
		if blocked.Disposition != gotable.GuardRefused || blocked.Selected != 3 || !slices.Equal(blocked.Visited, []string{"sending"}) || len(blocked.Checks) != 2 || !slices.Equal(blocked.Checks[0].Failed, []string{"attempt"}) {
			t.Fatal(blocked)
		}
		parent := trace.Explain(s, m.EventAckV2V2()).Report
		if parent.Selected != 4 || !slices.Equal(parent.Visited, []string{"sending", "session"}) || !slices.Equal(parent.Checks[1].Failed, []string{"part", "attempt"}) {
			t.Fatal(parent)
		}
		parent.Visited[0] = "corrupt"
		if trace.Explain(s, m.EventAckV2V2()).Report.Visited[0] != "sending" {
			t.Fatal("shared result")
		}
		local := trace.Explain(s, m.EventAckV1V2()).Report
		if local.Selected != 2 || len(local.Visited) != 1 {
			t.Fatal(local)
		}
	}
	miss := trace.Explain(paused, m.EventAckV1V1()).Report
	if miss.Disposition != gotable.GuardUnmatched || miss.Selected != 0 || len(miss.Checks) != 0 {
		t.Fatal(miss)
	}
}
