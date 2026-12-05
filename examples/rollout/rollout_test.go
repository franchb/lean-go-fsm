package rollout_test

import (
	"testing"

	rollout "github.com/franchb/lean-go-fsm/examples/rollout/machine"
	"github.com/franchb/lean-go-fsm/internal/oracletest"
)

var model = oracletest.Model[rollout.State, rollout.Event, rollout.Action]{
	States: []rollout.State{rollout.StateNeitherReady(), rollout.StateContainersOnly(), rollout.StateTargetOnly(), rollout.StateBothReady(), rollout.StateAborted()},
	Events: []rollout.Event{
		rollout.EventContainersReady(), rollout.EventContainersNotReady(), rollout.EventTargetHealthy(), rollout.EventTargetUnhealthy(),
		rollout.EventObserveNeitherReady(), rollout.EventObserveContainersOnly(), rollout.EventObserveTargetOnly(), rollout.EventObserveBothReady(),
		rollout.EventReviewHealthyTarget(), rollout.EventReviewHealthyTargetAndAbort(),
	},
	Step: rollout.Step,
}

func TestTransitions(t *testing.T) { model.CheckTable(t) }
func FuzzStep(f *testing.F)        { model.Fuzz(f) }
