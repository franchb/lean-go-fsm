package link

import (
	"context"

	"github.com/qmuntal/stateless"
)

//go:generate lean-go-fsm import-stateless dynamic.go Triage -o triage-model
//go:generate lean-go-fsm gen triage-model/source/StatelessTriage.lean -o triage
func Triage() *stateless.StateMachine {
	sm := stateless.NewStateMachine("triage")
	sm.Configure("intake").PermitDynamic("score", func(_ context.Context, args ...any) (stateless.State, error) {
		x := args[0].(byte)
		if x < 32 {
			return "manual", nil
		}
		if x >= 32 && x < 200 {
			return "pipe", nil
		}
		return "escalated", nil
	})
	sm.Configure("triage").SubstateOf("intake")
	sm.Configure("manual").SubstateOf("intake").Permit("score", "triage", func(_ context.Context, args ...any) bool {
		return args[0].(uint8) == 32
	})
	sm.Configure("escalated").Permit("reset", "triage")
	sm.Configure("pipe").InitialTransition("inbox")
	sm.Configure("inbox").SubstateOf("pipe").InitialTransition("queued")
	sm.Configure("queued").SubstateOf("inbox").Permit("reset", "triage")
	return sm
}

//go:generate lean-go-fsm import-stateless dynamic.go SingleLeaf -o single-model
//go:generate lean-go-fsm gen single-model/source/StatelessSingleLeaf.lean -o single
func SingleLeaf() *stateless.StateMachine {
	sm := stateless.NewStateMachine("idle")
	sm.Configure("idle").PermitDynamic("ping", func(context.Context, ...any) (stateless.State, error) {
		return "idle", nil
	})
	return sm
}
