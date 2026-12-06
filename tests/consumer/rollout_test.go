package consumer_test

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"testing"

	rollout "github.com/franchb/lean-go-fsm/examples/rollout/machine"
)

func TestRolloutRestoresBothObservations(t *testing.T) {
	containersUp, targetUp := rollout.EventContainersReady(), rollout.EventTargetHealthy()
	containersDown, targetDown := rollout.EventContainersNotReady(), rollout.EventTargetUnhealthy()
	containerChange, targetChange := rollout.ActionContainersChanged(), rollout.ActionTargetChanged()
	for _, tc := range []struct {
		name                      string
		first, second             rollout.Event
		partial                   rollout.State
		firstAction, secondAction rollout.Action
	}{
		{"containers first", containersUp, targetUp, rollout.StateContainersOnly(), containerChange, targetChange},
		{"target first", targetUp, containersUp, rollout.StateTargetOnly(), targetChange, containerChange},
	} {
		t.Run(tc.name, func(t *testing.T) {
			initial := rollout.Initial()
			if initial != rollout.StateNeitherReady() || rollout.InState(initial, rollout.NodeBothReady()) {
				t.Fatal(initial)
			}
			partial, actions := rollout.Step(initial, tc.first)
			if partial != tc.partial || !slices.Equal(actions, []rollout.Action{tc.firstAction}) || rollout.InState(partial, rollout.NodeBothReady()) {
				t.Fatalf("first observation: %v %v", partial, actions)
			}
			b, err := json.Marshal(partial)
			if err != nil {
				t.Fatal(err)
			}
			var restored rollout.State
			if err := json.Unmarshal(b, &restored); err != nil || restored != partial {
				t.Fatalf("restore %s: %v, %v", b, restored, err)
			}
			if s, out := rollout.Step(restored, tc.first); s != partial || len(out) != 0 {
				t.Fatalf("duplicate observation: %v %v", s, out)
			}
			both, actions := rollout.Step(restored, tc.second)
			if !rollout.InState(both, rollout.NodeBothReady()) || !slices.Equal(actions, []rollout.Action{tc.secondAction, rollout.ActionBecameReady()}) {
				t.Fatalf("second observation: %v %v", both, actions)
			}
			for _, loss := range []struct {
				event  rollout.Event
				state  rollout.State
				action rollout.Action
			}{
				{containersDown, rollout.StateTargetOnly(), containerChange},
				{targetDown, rollout.StateContainersOnly(), targetChange},
			} {
				s, out := rollout.Step(both, loss.event)
				if s != loss.state || rollout.InState(s, rollout.NodeBothReady()) || !slices.Equal(out, []rollout.Action{loss.action, rollout.ActionLostReady()}) {
					t.Fatalf("revocation %v: %v %v", loss.event, s, out)
				}
			}
		})
	}
}

func TestRolloutRestoresReadyAndSignalsEachCrossing(t *testing.T) {
	state := rollout.Initial()
	var crossings []rollout.Action
	apply := func(e rollout.Event, wantState rollout.State, want ...rollout.Action) {
		t.Helper()
		next, actions := rollout.Step(state, e)
		if next != wantState || !slices.Equal(actions, want) {
			t.Fatalf("Step(%v, %v) = %v, %v; want %v, %v", state, e, next, actions, wantState, want)
		}
		state = next
		for _, action := range actions {
			if action == rollout.ActionBecameReady() || action == rollout.ActionLostReady() {
				crossings = append(crossings, action)
			}
		}
	}

	apply(rollout.EventContainersReady(), rollout.StateContainersOnly(), rollout.ActionContainersChanged())
	apply(rollout.EventTargetHealthy(), rollout.StateBothReady(), rollout.ActionTargetChanged(), rollout.ActionBecameReady())

	const alpha9Ready = `{"version":1,"machine":"Rollout","state":"Rollout.State.BothReady"}`
	snapshot, err := json.Marshal(state)
	if err != nil || string(snapshot) != alpha9Ready {
		t.Fatalf("ready snapshot = %s, %v", snapshot, err)
	}
	var restored rollout.State
	if err := json.Unmarshal([]byte(alpha9Ready), &restored); err != nil {
		t.Fatal(err)
	}
	state = restored
	apply(rollout.EventTargetHealthy(), rollout.StateBothReady())
	apply(rollout.EventTargetUnhealthy(), rollout.StateContainersOnly(), rollout.ActionTargetChanged(), rollout.ActionLostReady())
	apply(rollout.EventTargetHealthy(), rollout.StateBothReady(), rollout.ActionTargetChanged(), rollout.ActionBecameReady())
	if !slices.Equal(crossings, []rollout.Action{rollout.ActionBecameReady(), rollout.ActionLostReady(), rollout.ActionBecameReady()}) {
		t.Fatalf("readiness actions = %v", crossings)
	}
}

func TestRolloutWholeObservationAfterAlpha10Restore(t *testing.T) {
	snapshot, err := os.ReadFile("testdata/alpha10-containers-only.json")
	if err != nil {
		t.Fatal(err)
	}
	var state rollout.State
	if err := json.Unmarshal(snapshot, &state); err != nil {
		t.Fatal(err)
	}
	if state != rollout.StateContainersOnly() {
		t.Fatalf("restored %v, want ContainersOnly", state)
	}
	for _, tc := range []struct {
		event   rollout.Event
		state   rollout.State
		actions []rollout.Action
	}{
		{rollout.EventObserveTargetOnly(), rollout.StateTargetOnly(), []rollout.Action{rollout.ActionContainersChanged(), rollout.ActionTargetChanged()}},
		{rollout.EventObserveTargetOnly(), rollout.StateTargetOnly(), nil},
		{rollout.EventObserveBothReady(), rollout.StateBothReady(), []rollout.Action{rollout.ActionContainersChanged(), rollout.ActionBecameReady()}},
	} {
		next, actions := rollout.Step(state, tc.event)
		if next != tc.state || !slices.Equal(actions, tc.actions) {
			t.Fatalf("Step(%v, %v) = %v %v, want %v %v", state, tc.event, next, actions, tc.state, tc.actions)
		}
		state = next
	}
}

// Preserve the snapshot and every action name in emission order on the wire.
func encodeRolloutResult(t *testing.T, state rollout.State, actions []rollout.Action) []byte {
	t.Helper()
	result := struct {
		State   rollout.State
		Actions []string
	}{State: state}
	for _, a := range actions {
		result.Actions = append(result.Actions, a.String())
	}
	data, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

type rolloutReview struct {
	name       string
	event      rollout.Event
	next       rollout.State
	candidates []rollout.Candidate
	emissions  []rollout.Emission
}

func (r rolloutReview) check(t *testing.T, state rollout.State) {
	t.Helper()
	report := rollout.Explain(state, r.event)
	if !reflect.DeepEqual(report.Candidates, r.candidates) || !slices.Equal(report.Emissions, r.emissions) {
		t.Fatalf("Explain(%v, %v) = %+v, want candidates %+v, emissions %v", state, r.event, report, r.candidates, r.emissions)
	}
	next, actions := rollout.Step(state, r.event)
	explainedState, explainedActions := report.Result()
	got, want := encodeRolloutResult(t, explainedState, explainedActions), encodeRolloutResult(t, next, actions)
	sameActions := slices.EqualFunc(actions, r.emissions, func(a rollout.Action, e rollout.Emission) bool {
		return a == e.Action
	})
	if next != r.next || !sameActions || !bytes.Equal(got, want) {
		t.Fatalf("Explain result %s, Step result %s, want next state %v", got, want, r.next)
	}
	if next == rollout.StateAborted() && (!rollout.InState(next, rollout.NodeAborted()) ||
		rollout.InState(next, rollout.NodeMonitoring()) || len(rollout.EnabledEvents(next)) != 0) {
		t.Fatalf("aborted rollout still active or accepting events: %v", next)
	}
	again, actions := rollout.Step(next, rollout.EventReviewHealthyTarget())
	if again != next || len(actions) != 0 {
		t.Fatalf("replayed review in %v returned %v %v", next, again, actions)
	}
}

func TestRolloutRestoredCompetingTransitions(t *testing.T) {
	saved, err := os.ReadFile("testdata/alpha10-containers-only.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []rolloutReview{
		{
			name: "promotion", event: rollout.EventReviewHealthyTarget(), next: rollout.StateBothReady(),
			candidates: []rollout.Candidate{{Handler: rollout.HandlerUpdateTarget()}},
			emissions: []rollout.Emission{
				{Action: rollout.ActionTargetChanged(), Phase: rollout.PhaseTransition()},
				{Action: rollout.ActionBecameReady(), Phase: rollout.PhasePredicate()},
				{Action: rollout.ActionPromote(), Phase: rollout.PhaseTransition()},
			},
		},
		{
			name: "abort wins", event: rollout.EventReviewHealthyTargetAndAbort(), next: rollout.StateAborted(),
			candidates: []rollout.Candidate{
				{Handler: rollout.HandlerAbort()},
				{Handler: rollout.HandlerUpdateTarget(), Conflict: &rollout.ExitConflict{Winner: rollout.HandlerAbort(), SharedExit: rollout.NodeTargetDown()}},
			},
			emissions: []rollout.Emission{
				{Action: rollout.ActionExitContainers(), Phase: rollout.PhaseExit()},
				{Action: rollout.ActionExitTarget(), Phase: rollout.PhaseExit()},
				{Action: rollout.ActionExitMonitoring(), Phase: rollout.PhaseExit()},
				{Action: rollout.ActionAbortRollout(), Phase: rollout.PhaseTransition()},
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var state rollout.State
			if err := json.Unmarshal(saved, &state); err != nil {
				t.Fatal(err)
			}
			if !rollout.InState(state, rollout.NodeMonitoring()) || !rollout.InState(state, rollout.NodeContainersUp()) ||
				!rollout.InState(state, rollout.NodeTargetDown()) || !rollout.Enabled(state, tc.event) {
				t.Fatalf("unexpected active regions or disabled review in %v", state)
			}
			tc.check(t, state)
		})
	}
}

func TestRolloutExplanationOrder(t *testing.T) {
	report := rollout.Explain(rollout.StateNeitherReady(), rollout.EventObserveBothReady())
	candidates := []rollout.Candidate{{Handler: rollout.HandlerUpdateTarget()}, {Handler: rollout.HandlerUpdateContainers()}}
	if !slices.Equal(report.Candidates, candidates) {
		t.Fatalf("priority order = %v", report.Candidates)
	}
	want := []rollout.Emission{
		{Action: rollout.ActionContainersChanged(), Phase: rollout.PhaseTransition()},
		{Action: rollout.ActionTargetChanged(), Phase: rollout.PhaseTransition()},
		{Action: rollout.ActionBecameReady(), Phase: rollout.PhasePredicate()},
	}
	if !slices.Equal(report.Emissions, want) {
		t.Fatalf("emission order = %v", report.Emissions)
	}
	terminal := rollout.Explain(rollout.StateAborted(), rollout.EventReviewHealthyTargetAndAbort())
	state, actions := terminal.Result()
	if state != rollout.StateAborted() || actions != nil || len(terminal.Candidates) != 0 {
		t.Fatalf("aborted rollout reported work: %+v", terminal)
	}
}
