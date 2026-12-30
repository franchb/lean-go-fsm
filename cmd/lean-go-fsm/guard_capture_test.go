package main

import (
	"testing"

	"github.com/franchb/lean-go-fsm/gotable"
)

func TestGuardedExecutorRequiresProjectionProofs(t *testing.T) {
	chart := gotable.GuardedChart[string, string, string, uint8]{
		Name: "Upload", Initial: "active", Nodes: []gotable.Node[string, string]{{ID: "active"}},
		Fields: []string{"part"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}},
		Inputs: []gotable.Tuple[string, uint8]{{Kind: "ack", Values: []uint8{2}}}, Actions: []string{"review"},
		Handlers: []gotable.GuardedHandler[string, string, string, uint8]{
			{TupleRule: gotable.TupleRule[string, string, string, uint8]{Source: "active", Event: "ack", When: []gotable.Compare{gotable.Any}, Actions: []string{"review"}}, Stay: true},
		},
		Bindings: []gotable.GuardBinding[string]{{Action: "review", Phase: gotable.AfterCommit, Arguments: []gotable.GuardArgument{
			{Name: "requested", Field: "part", Source: gotable.CaptureInput}, {Name: "active", Field: "part", Source: gotable.CaptureBefore},
		}}},
	}
	tbl, err := chart.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	requireExecutorProofs(t, checkedTable{Table: tbl}, "bindGuardPayload", "selectGuardPayload", "retainGuardPayload")
}
