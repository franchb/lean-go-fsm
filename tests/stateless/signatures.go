package link

import (
	"context"
	"reflect"

	"github.com/qmuntal/stateless"
)

//go:generate lean-go-fsm import-stateless signatures.go Review -o review-model
//go:generate lean-go-fsm gen review-model/source/StatelessReview.lean -o review

func Review() *stateless.StateMachine {
	sm := stateless.NewStateMachine("waiting")
	sm.SetTriggerParameters("score", reflect.TypeOf(uint8(0)), reflect.TypeOf(false))
	sm.SetTriggerParameters("reset")
	sm.Configure("waiting").Permit("score", "approved", func(_ context.Context, args ...any) bool { return args[0].(uint8) >= 128 && args[1].(bool) })
	sm.Configure("approved").Permit("reset", "waiting")
	return sm
}
