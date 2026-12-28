package link_test

import (
	"encoding/json"
	"os"
	"testing"

	"example.org/link"
	m "example.org/link/review"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

func TestTypedGuardFixtures(t *testing.T) {
	data, err := os.ReadFile("review.json")
	if err != nil {
		t.Fatal(err)
	}
	var f fsmtest.TypedGuardSuite
	if err := json.Unmarshal(data, &f); err != nil {
		t.Fatal(err)
	}
	if f.Schema != "lean-go-fsm/guard-fixtures/v2" || f.Machine != "StatelessReview" || f.Initial != "waiting" {
		t.Fatal(f.Schema, f.Machine, f.Initial)
	}

	// Masked comparisons still need boundary probes on both flag branches.
	bounds := map[m.Input]int{m.InputReset(): 0}
	for lo, limit := range map[uint8]int{0: 127, 127: 128, 128: 129, 129: 255, 255: 256} {
		for _, verified := range []bool{false, true} {
			bounds[m.InputScore(lo, verified)] = limit
		}
	}
	type probe struct {
		source string
		input  m.Input
	}
	missing := map[probe]bool{}
	states := map[string]m.State{"waiting": m.StateWaiting(), "approved": m.StateApproved()}
	for _, c := range f.Classes {
		input, ok := m.BindTrigger(c.Trigger, c.Args()...)
		limit, expected := bounds[input]
		if !ok || !expected || limit != c.Limit {
			t.Fatalf("unexpected class %s%v ending at %d", c.Trigger, c.Args(), c.Limit)
		}
		delete(bounds, input)
		for source := range states {
			missing[probe{source, input}] = true
		}
	}
	if len(bounds) != 0 {
		t.Fatal("missing classes", bounds)
	}

	for _, trace := range f.Cases {
		if len(trace) == 0 || len(trace) > 2 {
			t.Fatalf("bad setup length %d", len(trace))
		}
		sm, state := link.Review(), m.Initial()
		for j, step := range trace {
			args := step.Args()
			input, ok := m.BindTrigger(step.Trigger, args...)
			if !ok || m.TriggerName(input) != step.Trigger {
				t.Fatalf("unbound %s%v", step.Trigger, args)
			}
			if sm.MustState() != step.Source || states[step.Source] != state {
				t.Fatal("source", step.Source, sm.MustState(), state)
			}
			can, err := sm.CanFire(step.Trigger, args...)
			if err != nil || can != step.Enabled || m.EnabledTrigger(state, input) != can {
				t.Fatal("availability", step, can, err)
			}
			err = sm.Fire(step.Trigger, args...)
			next, actions := m.StepTrigger(state, input)
			if (err == nil) != can || sm.MustState() != step.Target || states[step.Target] != next || len(actions) != 0 {
				t.Fatal("step", step, err, sm.MustState(), next, actions)
			}
			state = next
			if j+1 < len(trace) {
				if !can || input != m.InputScore(128, true) {
					t.Fatal("invalid setup", step)
				}
				continue
			}
			p := probe{step.Source, input}
			if !missing[p] {
				t.Fatal("duplicate or unexpected probe", p)
			}
			delete(missing, p)
		}
	}
	if len(missing) != 0 {
		t.Fatal("missing probes", missing)
	}
}
