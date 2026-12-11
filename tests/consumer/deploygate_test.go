package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	gate "github.com/franchb/lean-go-fsm/examples/deploygate/machine"
)

func TestDeploymentPolicyOutcomes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		policy gate.Event
		state  gate.State
		action gate.Action
	}{
		{"allow", gate.EventAllow(), gate.StateLive(), gate.ActionPublish()},
		{"deny", gate.EventDeny(), gate.StateReview(), gate.ActionQueueReview()},
		{"unavailable", gate.EventUnavailable(), gate.StateError(), gate.ActionReportUnavailable()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			next, effects := gate.Step(gate.Initial(), tc.policy)
			if next != tc.state || !slices.Equal(effects, []gate.Action{tc.action}) {
				t.Fatalf("policy %v returned %v %v, want %v [%v]", tc.policy, next, effects, tc.state, tc.action)
			}
		})
	}
}

func TestRestoredDeploymentFaultDiscardsPendingPublish(t *testing.T) {
	ready, effects := gate.Step(gate.Initial(), gate.EventPrepareNotes())
	if ready != gate.StateNotesReady() || len(effects) != 0 {
		t.Fatalf("preparing the sibling returned %v %v", ready, effects)
	}
	saved, err := json.Marshal(ready)
	if err != nil {
		t.Fatal(err)
	}
	var restored gate.State
	if err := json.Unmarshal(saved, &restored); err != nil {
		t.Fatal(err)
	}

	// Both branches start from the same restored snapshot. An available policy
	// confirms that the sibling would actually publish in this dispatch.
	next, effects := gate.Step(restored, gate.EventAllow())
	if next != gate.StateLiveWithNotes() || !slices.Equal(effects, []gate.Action{gate.ActionPublishNotes(), gate.ActionPublish()}) {
		t.Fatalf("allowed release returned %v %v", next, effects)
	}
	next, effects = gate.Step(restored, gate.EventUnavailable())
	if next != gate.StateErrorNotesReady() || !slices.Equal(effects, []gate.Action{gate.ActionReportUnavailable()}) {
		t.Fatalf("faulted release returned %v %v, want pending notes and only ReportUnavailable", next, effects)
	}
}
