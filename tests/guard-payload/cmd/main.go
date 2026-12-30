// Command cmd declares a chart and its named executor companion.
package main

import (
	"flag"
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	named := flag.Bool("named", false, "write the event and handler companion")
	flag.Parse()
	type rule = gotable.TupleRule[string, string, string, uint16]
	upload := gotable.GuardedChart[string, string, string, uint16]{
		Name: "Upload", Initial: "session",
		Nodes: []gotable.Node[string, string]{
			{ID: "session", Initial: "sending"}, {ID: "sending", Parent: "session"},
		},
		Fields: []string{"part", "attempt"}, InitialData: []uint16{1, 1}, Domain: [][]uint16{{1, 1}, {2, 1}},
		Inputs: []gotable.Tuple[string, uint16]{
			{Kind: "ack", Values: []uint16{1, 1}}, {Kind: "ack", Values: []uint16{1, 2}},
			{Kind: "ack", Values: []uint16{2, 1}},
		},
		Actions: []string{"record", "review"},
		Handlers: []gotable.GuardedHandler[string, string, string, uint16]{
			{TupleRule: rule{Source: "sending", Event: "ack", When: []gotable.Compare{gotable.Equal, gotable.Equal},
				Set:     []gotable.Assignment[uint16]{{Op: gotable.SetValue, Value: 2}, {Op: gotable.Keep}},
				Actions: []string{"record"}}, Stay: true},
			{TupleRule: rule{Source: "sending", Event: "ack", When: []gotable.Compare{gotable.Equal, gotable.Different}, Refuse: true}},
			{TupleRule: rule{Source: "session", Event: "ack", When: []gotable.Compare{gotable.Any, gotable.Any},
				Actions: []string{"review", "review"}}, Stay: true},
		},
		Bindings: []gotable.GuardBinding[string]{
			{Action: "record", Phase: gotable.Transactional, Arguments: []gotable.GuardArgument{
				{Name: "active", Source: gotable.CaptureBefore, Field: "part"},
				{Name: "next", Source: gotable.CaptureAfter, Field: "part"},
			}},
			{Action: "review", Phase: gotable.AfterCommit, Arguments: []gotable.GuardArgument{
				{Name: "requested", Source: gotable.CaptureInput, Field: "part"},
				{Name: "active", Source: gotable.CaptureBefore, Field: "part"},
			}},
		},
	}
	if *named {
		if err := upload.WriteNamed(os.Stdout, "upload", "example.org/guard-payload/machine"); err != nil {
			log.Fatal(err)
		}
		return
	}
	table, err := upload.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
