package door

import (
	"context"

	"github.com/looplab/fsm"
)

//go:generate lean-go-fsm import-looplab hooks.go NewGate -o hookmodel
//go:generate lean-go-fsm gen hookmodel/source/LooplabNewGate.lean -o hookmachine

func NewGate(emit func(string)) *fsm.FSM {
	return fsm.NewFSM("locked", fsm.Events{
		{Name: "open", Src: []string{"locked"}, Dst: "unlocked"},
		{Name: "tap", Src: []string{"unlocked"}, Dst: "unlocked"},
	}, fsm.Callbacks{
		"before_open":    func(context.Context, *fsm.Event) { emit("beforeOpen") },
		"before_event":   func(context.Context, *fsm.Event) { emit("beforeAny") },
		"leave_locked":   func(context.Context, *fsm.Event) { emit("leaveLocked") },
		"leave_state":    func(context.Context, *fsm.Event) { emit("leaveAny") },
		"enter_unlocked": func(context.Context, *fsm.Event) { emit("enterUnlocked") },
		"enter_state":    func(context.Context, *fsm.Event) { emit("enterAny") },
		"after_open":     func(context.Context, *fsm.Event) { emit("afterOpen") },
		"after_event":    func(context.Context, *fsm.Event) { emit("afterAny") },
		"before_tap":     func(context.Context, *fsm.Event) { emit("beforeTap") },
		"after_tap":      func(context.Context, *fsm.Event) { emit("afterTap") },
	})
}
