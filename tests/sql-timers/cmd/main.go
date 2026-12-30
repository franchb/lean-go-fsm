// Command cmd declares a guarded upload, a timeout and its typed executor.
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
		Name: "Upload", Initial: "active",
		Nodes: []gotable.Node[string, string]{
			{ID: "active"}, {ID: "stopped", Entry: []string{"notify"}}, {ID: "expired", Entry: []string{"notify", "notify"}},
		},
		Actions: []string{"arm", "disarm", "notify"},
		Fields:  []string{"attempt"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}},
		Inputs: []gotable.Tuple[string, uint8]{
			{Kind: "retry", Values: []uint8{1}}, {Kind: "retry", Values: []uint8{2}},
			{Kind: "cancel", Values: []uint8{1}}, {Kind: "expire", Values: []uint8{0}},
		},
		Handlers: []gotable.GuardedHandler[string, string, string, uint8]{
			{TupleRule: rule{Source: "active", Event: "retry", When: []gotable.Compare{gotable.Equal}, Target: "active"}},
			{TupleRule: rule{Source: "active", Event: "cancel", When: []gotable.Compare{gotable.Equal}, Target: "stopped"}},
		},
		Timers: []gotable.TimerSpec{{Owner: "active", Target: "expired", Arm: "arm", Cancel: "disarm", Timeout: "expire", Delay: 5}},
	}
	for _, action := range chart.Actions {
		phase := gotable.Transactional
		if action == "notify" {
			phase = gotable.AfterCommit
		}
		chart.Bindings = append(chart.Bindings, gotable.GuardBinding[string]{
			Action: action, Phase: phase,
			Arguments: []gotable.GuardArgument{
				{Name: "requested", Field: "attempt", Source: gotable.CaptureInput},
				{Name: "active", Field: "attempt", Source: gotable.CaptureBefore},
			},
		})
	}
	if *named {
		if err := chart.WriteNamed(os.Stdout, "upload", "example.org/sql-timers/machine"); err != nil {
			log.Fatal(err)
		}
		return
	}
	table, err := chart.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err = table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
