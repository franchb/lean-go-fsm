package policy

import (
	"fmt"
	"github.com/franchb/lean-go-fsm/gotable"
)

func Barrier(contested bool) gotable.Parallel[State, Event, Action] {
	p := gotable.Parallel[State, Event, Action]{Name: "Barrier", Events: []Event{"finish", "miss"}, Actions: []Action{"visit", "joined"}, Complete: "joined", ReachableLimit: 2}
	for i := range 9 {
		claim := ""
		if contested && i < 2 {
			claim = "worker"
		}
		p.Regions = append(p.Regions, Task{Name: fmt.Sprintf("Lane%d", i), Initial: "a", Final: "z", States: []State{"a", "z"},
			Rows: []gotable.Proposal[State, Event, Action]{{Source: "a", Event: "finish", Target: "z", Claim: claim, Actions: []Action{"visit"}}}})
	}
	return p
}

func BarrierTable() (gotable.Table[string, string, string], error) { return Barrier(false).Table() }
