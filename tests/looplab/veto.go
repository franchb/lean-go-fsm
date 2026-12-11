package door

import (
	"context"
	"errors"
	"github.com/looplab/fsm"
)

//go:generate lean-go-fsm import-looplab veto.go NewRelease -o vetomodel
//go:generate lean-go-fsm gen vetomodel/source/LooplabNewRelease.lean -o vetomachine

func NewRelease(emit func(string)) *fsm.FSM {
	return fsm.NewFSM("review", fsm.Events{
		{Name: "release", Src: []string{"review"}, Dst: "sent"},
		{Name: "override", Src: []string{"review"}, Dst: "sent"},
		{Name: "ping", Src: []string{"review"}, Dst: "review"},
	}, fsm.Callbacks{
		"before_release": func(context.Context, *fsm.Event) { emit("requested") },
		"before_override": func(_ context.Context, e *fsm.Event) {
			emit("override")
			if e.Args[0].(bool) {
				e.Cancel(errors.New("denied"))
			}
		},
		"before_event": func(context.Context, *fsm.Event) { emit("seen") },
		"leave_review": func(_ context.Context, e *fsm.Event) {
			if e.Args[0].(bool) {
				e.Cancel(errors.New("locked"))
			}
		},
		"leave_state": func(context.Context, *fsm.Event) { emit("left") },
		"enter_sent":  func(context.Context, *fsm.Event) { emit("sent") },
		"after_event": func(context.Context, *fsm.Event) { emit("done") },
	})
}
