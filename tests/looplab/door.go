package door

import "github.com/looplab/fsm"

//go:generate lean-go-fsm import-looplab door.go NewDoor -o model
//go:generate lean-go-fsm gen model/source/LooplabNewDoor.lean -o machine

func NewDoor() *fsm.FSM {
	return fsm.NewFSM("closed", fsm.Events{
		{Name: "open", Src: []string{"closed", "ajar"}, Dst: "open"},
		{Name: "nudge", Src: []string{"closed"}, Dst: "ajar"},
		{Name: "close", Src: []string{"ajar", "open"}, Dst: "closed"},
		{Name: "knock", Src: []string{"closed"}, Dst: "closed"},
	}, fsm.Callbacks{})
}
