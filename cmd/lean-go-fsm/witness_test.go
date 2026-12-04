package main

import (
	"slices"
	"testing"
)

func TestWitnessChoosesShortestTraceInOldEventOrder(t *testing.T) {
	old, next := graphFixture(), graphFixture()
	ready := old.States[1]
	resume, hold := old.Events[0], old.Events[1]
	// Both events can distinguish the models at Ready. Row order and the new
	// event order must not affect which shortest trace is returned.
	for _, e := range []string{hold, resume} {
		next.Transitions = append(next.Transitions, transition{Source: ready, Event: e, Target: ready, Actions: []string{}})
	}
	slices.Reverse(next.Events)
	report, err := shortestWitness(old, next, nil, "")
	if err != nil || !report.Found || !slices.Equal(report.Events, []string{resume, resume}) ||
		!slices.Equal(report.SharedEvents, old.Events) || report.Old.Enabled || !report.New.Enabled ||
		report.Old.State != ready || report.New.State != ready || len(report.New.Actions) != 0 {
		t.Fatalf("two-step witness: %+v, %v", report, err)
	}

	// A one-step difference on the later event wins over the longer path.
	next.Transitions[1].Target = ready
	report, err = shortestWitness(old, next, nil, "")
	if err != nil || !report.Found || !slices.Equal(report.Events, []string{hold}) ||
		report.Old.State != old.Initial || report.New.State != ready {
		t.Fatalf("one-step witness: %+v, %v", report, err)
	}
}

func TestWitnessRawIDsAfterRenameAndActionOrder(t *testing.T) {
	old := graphFixture()
	renames := map[string]string{old.Initial: "Demo.State.Suspended", old.States[1]: "Demo.State.Open"}
	next := alignStates(old, renames)
	next.Transitions[0].Actions = []string{"Demo.Action.B", "Demo.Action.B", "Demo.Action.A"}
	r, err := shortestWitness(old, next, renames, old.Initial)
	if err != nil || !r.Found || !slices.Equal(r.Events, old.Events[:1]) ||
		r.Start != (statePair{old.Initial, next.Initial}) || r.Old.State != old.States[1] || r.New.State != next.States[1] ||
		!slices.Equal(r.Old.Actions, old.Transitions[0].Actions) || !slices.Equal(r.New.Actions, next.Transitions[0].Actions) {
		t.Fatalf("renamed witness: %+v, %v", r, err)
	}
}

func TestWitnessSearchScope(t *testing.T) {
	old, next := graphFixture(), graphFixture()
	hidden, added := "Demo.State.Hidden", "Demo.Event.New"
	old.States, next.States = append(old.States, hidden), append(next.States, hidden)
	next.Events = append(next.Events, added)
	next.Transitions = append(next.Transitions,
		transition{Source: next.Initial, Event: added, Target: hidden, Actions: []string{}},
		transition{Source: hidden, Event: next.Events[0], Target: hidden, Actions: []string{}},
	)
	r, err := shortestWitness(old, next, nil, "")
	if err != nil || r.Found || len(r.Events) != 0 || !slices.Equal(r.SharedEvents, old.Events) {
		t.Fatalf("unreachable on shared events: %+v, %v", r, err)
	}
	r, err = shortestWitness(old, next, nil, hidden)
	if err != nil || !r.Found || !slices.Equal(r.Events, old.Events[:1]) {
		t.Fatalf("saved start: %+v, %v", r, err)
	}
	next.Initial = hidden
	r, err = shortestWitness(old, next, nil, "")
	if err != nil || !r.Found || r.Events == nil || len(r.Events) != 0 || r.Old != nil || r.New != nil {
		t.Fatalf("initial difference: %+v, %v", r, err)
	}
}
