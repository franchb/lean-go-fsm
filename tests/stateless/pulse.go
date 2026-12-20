package link

import (
	"context"

	"github.com/qmuntal/stateless"
)

//go:generate lean-go-fsm import-stateless pulse.go Pulse -o pulse-model
//go:generate lean-go-fsm gen pulse-model/source/StatelessPulse.lean -o pulse
func Pulse(emit func(string)) *stateless.StateMachine {
	sm := stateless.NewStateMachine("ready")
	sm.Configure("ready").
		OnExit(func(context.Context, ...any) error { emit("stop"); return nil }).
		OnEntry(func(context.Context, ...any) error { emit("start"); return nil }).
		OnEntryFrom("repeat", func(context.Context, ...any) error { emit("record"); return nil }).
		PermitReentry("repeat", func(_ context.Context, args ...any) bool { return args[0].(uint8) > 0 })
	return sm
}
