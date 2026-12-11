package link

import (
	"context"
	"github.com/qmuntal/stateless"
)

//go:generate lean-go-fsm import-stateless labels.go Labels -o labels-model
//go:generate lean-go-fsm gen labels-model/source/StatelessLabels.lean -o labels
func Labels() *stateless.StateMachine {
	sm := stateless.NewStateMachine("start")
	sm.Configure("start").Ignore("", func(_ context.Context, args ...any) bool { return args[0].(byte) <= 1 }).
		Ignore("tick/7", func(_ context.Context, args ...any) bool { return args[0].(byte) == 1 }).
		Ignore("着", func(_ context.Context, args ...any) bool { return args[0].(byte) == 1 })
	return sm
}
