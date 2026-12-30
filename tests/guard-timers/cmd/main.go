// Command cmd declares a part upload with a timeout on the current attempt.
package main

import (
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	type rule = gotable.TupleRule[string, string, string, uint8]
	chart := gotable.GuardedChart[string, string, string, uint8]{
		Name: "Attempt", Initial: "session",
		Nodes: []gotable.Node[string, string]{
			{ID: "session", Initial: "sending"},
			{ID: "sending", Parent: "session"},
			{ID: "expired", Entry: []string{"notify"}},
		},
		Actions: []string{"arm", "cancel", "notify", "record"},
		Fields:  []string{"part", "attempt"}, InitialData: []uint8{1, 1}, Domain: [][]uint8{{1, 1}},
		Inputs: []gotable.Tuple[string, uint8]{
			{Kind: "ack", Values: []uint8{1, 1}}, {Kind: "ack", Values: []uint8{1, 2}},
			{Kind: "retry", Values: []uint8{1, 1}}, {Kind: "timeout", Values: []uint8{0, 0}},
		},
		Handlers: []gotable.GuardedHandler[string, string, string, uint8]{
			{TupleRule: rule{Source: "sending", Event: "ack", When: []gotable.Compare{gotable.Equal, gotable.Different}, Refuse: true}},
			{TupleRule: rule{Source: "session", Event: "ack", When: []gotable.Compare{gotable.Any, gotable.Any}, Actions: []string{"record"}}, Stay: true},
			{TupleRule: rule{Source: "session", Event: "retry", When: []gotable.Compare{gotable.Equal, gotable.Equal}, Target: "session"}},
		},
		Timers: []gotable.Timer[string, string, string]{
			{Owner: "session", Target: "expired", Arm: "arm", Cancel: "cancel", Timeout: "timeout", Delay: 10},
		},
	}
	table, err := chart.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
