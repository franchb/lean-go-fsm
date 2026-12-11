package link

import (
	"context"

	"github.com/qmuntal/stateless"
)

//go:generate lean-go-fsm import-stateless guarded.go Routing -o guarded-model
//go:generate lean-go-fsm gen guarded-model/source/StatelessRouting.lean -o guarded
func Routing() *stateless.StateMachine {
	sm := stateless.NewStateMachine("review")
	review := sm.Configure("review").SubstateOf("open")
	review.Permit("score", "queue", func(_ context.Context, args ...any) bool {
		return args[0].(byte) == 2
	})
	sm.Configure("open").Permit("score", "ordinary", func(_ context.Context, args ...any) bool {
		x := args[0].(uint8)
		return 2 <= x && x <= 3
	}).Permit("hold", "ordinary", func(_ context.Context, args ...any) bool {
		return args[0].(uint8) < 254
	}).Ignore("hold", func(_ context.Context, args ...any) bool {
		return args[0].(uint8) >= 254
	})
	review.Ignore("hold", func(_ context.Context, args ...any) bool {
		return args[0].(uint8) == 254
	}).Permit("hold", "fast", func(_ context.Context, args ...any) bool {
		return args[0].(uint8) == 1
	})
	sm.Configure("queue").InitialTransition("fast")
	sm.Configure("fast").SubstateOf("queue").Permit("reset", "review")
	sm.Configure("ordinary").Permit("reset", "review")
	return sm
}
