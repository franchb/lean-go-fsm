package link

import (
	"context"
	"github.com/qmuntal/stateless"
)

//go:generate lean-go-fsm import-stateless heartbeat.go Heartbeat -o heartbeat-model
//go:generate lean-go-fsm gen heartbeat-model/source/StatelessHeartbeat.lean -o heartbeat

func Heartbeat(emit func(string)) *stateless.StateMachine {
	sm := stateless.NewStateMachine("ready")
	sm.Configure("session").InternalTransition("beat", func(context.Context, ...any) error { emit("parent"); return nil }, func(_ context.Context, args ...any) bool { return args[0].(uint8) < 255 })
	sm.Configure("ready").SubstateOf("session").
		OnEntry(func(context.Context, ...any) error { emit("enter"); return nil }).
		OnExit(func(context.Context, ...any) error { emit("exit"); return nil }).
		InternalTransition("beat", func(context.Context, ...any) error { emit("local"); emit("record"); return nil }, func(_ context.Context, args ...any) bool { return args[0].(uint8) < 32 }).
		Ignore("beat", func(_ context.Context, args ...any) bool { return args[0].(uint8) == 32 }).
		PermitReentry("beat", func(_ context.Context, args ...any) bool { return args[0].(uint8) == 33 }).
		Permit("wait", "waiting")
	sm.Configure("waiting").SubstateOf("session")
	return sm
}
