// Command cmd declares an upload with separate session and attempt deadlines.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	named := flag.Bool("named", false, "write the typed companion")
	flag.Parse()
	type rule = gotable.TupleRule[string, string, string, uint8]
	chart := gotable.GuardedChart[string, string, string, uint8]{
		Name: "Upload", Initial: "session",
		Nodes: []gotable.Node[string, string]{
			{ID: "session", Initial: "sending", History: gotable.Deep},
			{ID: "sending", Parent: "session"},
			{ID: "expired"},
		},
		Actions: []string{"open", "close", "begin", "cancel", "record"},
		Fields:  []string{"attempt"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}, {2}},
		Inputs: []gotable.Tuple[string, uint8]{
			{Kind: "retry", Values: []uint8{1}}, {Kind: "retry", Values: []uint8{2}},
			{Kind: "short", Values: []uint8{0}}, {Kind: "long", Values: []uint8{0}},
		},
		Handlers: []gotable.GuardedHandler[string, string, string, uint8]{
			{TupleRule: rule{Source: "sending", Event: "retry", When: []gotable.Compare{gotable.LessEqual}, Refuse: true}},
			{TupleRule: rule{Source: "session", Event: "retry", When: []gotable.Compare{gotable.Any}, Target: "sending",
				Set: []gotable.Assignment[uint8]{{Op: gotable.StorePayload}}, Actions: []string{"record"}}, Internal: true},
		},
		Timers: []gotable.TimerSpec{
			{Owner: "session", Target: "expired", Arm: "open", Cancel: "close", Timeout: "long", Delay: 10},
			{Owner: "sending", Target: "sending", Arm: "begin", Cancel: "cancel", Timeout: "short", Delay: 8},
		},
	}
	for _, action := range chart.Actions {
		chart.Bindings = append(chart.Bindings, gotable.GuardBinding[string]{
			Action: action, Phase: gotable.Transactional,
			Arguments: []gotable.GuardArgument{
				{Name: "old", Source: gotable.CaptureBefore, Field: "attempt"},
				{Name: "next", Source: gotable.CaptureAfter, Field: "attempt"},
			},
		})
	}
	if *named {
		if err := chart.WriteNamed(os.Stdout, "upload", "example.org/guard-internal/machine"); err != nil {
			log.Fatal(err)
		}
		return
	}
	table, err := chart.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
