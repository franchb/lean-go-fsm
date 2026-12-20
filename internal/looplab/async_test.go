package looplab

import (
	"strings"
	"testing"
)

func TestAsyncGeneralLeave(t *testing.T) {
	const source = `package door
import "context"
import "github.com/looplab/fsm"
func NewDoor() *fsm.FSM {
 return fsm.NewFSM("a",fsm.Events{
 {Name:"open",Src:[]string{"a"},Dst:"b"},
 {Name:"stay",Src:[]string{"a"},Dst:"a"},
 },fsm.Callbacks{"leave_state":func(_ context.Context,e *fsm.Event){e.Async()}})
}`
	table, err := parseSource(t, source)
	if err != nil || len(table.Pending) != 1 || len(table.StepRows()) != 3 {
		t.Fatal(table, err)
	}
	for _, tc := range [][2]string{
		{"leave_state", "before_event"},
		{"leave_state", "enter_b"},
		{"e.Async()", "e.Async(true)"},
		{"e.Async()", "other.Async()"},
		{"e.Async()", "e.Async();e.Async()"},
		{"e.Async()", "if true {e.Async()}"},
		{"open", "completeAsync"},
	} {
		if _, err := parseSource(t, strings.Replace(source, tc[0], tc[1], 1)); err == nil {
			t.Fatal("accepted", tc)
		}
	}
}
