package door

import (
	"context"
	"github.com/looplab/fsm"
)

//go:generate lean-go-fsm import-looplab async.go NewJob -o asyncmodel
//go:generate lean-go-fsm gen asyncmodel/source/LooplabNewJob.lean -o job

func NewJob(emit func(string)) *fsm.FSM {
	return fsm.NewFSM("ready", fsm.Events{
		{Name: "run", Src: []string{"ready"}, Dst: "done"},
		{Name: "stop", Src: []string{"ready"}, Dst: "halted"},
		{Name: "ping", Src: []string{"ready"}, Dst: "ready"},
		{Name: "reset", Src: []string{"done", "halted"}, Dst: "ready"},
	}, fsm.Callbacks{
		"before_event": func(context.Context, *fsm.Event) { emit("before") },
		"leave_ready":  func(_ context.Context, e *fsm.Event) { emit("hold"); e.Async() },
		"leave_state":  func(context.Context, *fsm.Event) { emit("leave") },
		"enter_done":   func(context.Context, *fsm.Event) { emit("success") },
		"enter_state":  func(context.Context, *fsm.Event) { emit("enter") },
		"after_event":  func(context.Context, *fsm.Event) { emit("after") },
	})
}
