package link

import (
	"context"
	"github.com/qmuntal/stateless"
)

//go:generate lean-go-fsm import-stateless lifecycle.go Session -o session-model
//go:generate lean-go-fsm gen session-model/source/StatelessSession.lean -o session
func Session(emit func(string)) *stateless.StateMachine {
	sm := stateless.NewStateMachine("offline")
	sm.Configure("offline").InternalTransition("probe", func(context.Context, ...any) error { emit("ping"); return nil }).Permit("login", "connected").Permit("recover", "connected").
		OnExitWith("recover", func(context.Context, ...any) error { emit("saveRecovery"); return nil }).
		OnExit(func(context.Context, ...any) error { emit("leaveOffline"); return nil }).
		OnEntry(func(context.Context, ...any) error { emit("enterOffline"); return nil })
	sm.Configure("connected").InitialTransition("handshake").Permit("logout", "offline").PermitReentry("reset").
		OnEntry(func(context.Context, ...any) error { emit("openSocket"); emit("attach"); return nil }).
		OnEntryFrom("login", func(context.Context, ...any) error { emit("loginAudit"); return nil }).
		OnExitWith("logout", func(context.Context, ...any) error { emit("logoutAudit"); return nil }).
		OnExit(func(context.Context, ...any) error { emit("closeSocket"); return nil })
	sm.Configure("handshake").SubstateOf("connected").InitialTransition("hello").
		OnEntry(func(context.Context, ...any) error { emit("handshake"); return nil }).
		OnExit(func(context.Context, ...any) error { emit("stopHandshake"); return nil })
	sm.Configure("hello").SubstateOf("handshake").Permit("ready", "open").PermitReentry("retry").Ignore("ping").
		OnEntry(func(context.Context, ...any) error { emit("sendHello"); return nil }).
		OnEntryFrom("recover", func(context.Context, ...any) error { emit("restore"); return nil }).
		OnEntryFrom("retry", func(context.Context, ...any) error { emit("retryAudit"); return nil }).
		OnEntry(func(context.Context, ...any) error { emit("arm"); return nil }).
		OnExit(func(context.Context, ...any) error { emit("disarm"); return nil })
	sm.Configure("open").SubstateOf("connected").Permit("retry", "handshake").Permit("reconnect", "connected").
		OnEntry(func(context.Context, ...any) error { emit("online"); return nil }).
		OnExit(func(context.Context, ...any) error { emit("leaveOpen"); return nil })
	return sm
}
