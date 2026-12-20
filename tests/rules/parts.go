package policy

import "github.com/franchb/lean-go-fsm/gotable"

type PartNumber uint16
type Part = gotable.Tuple[State, PartNumber]
type Command = gotable.Tuple[Event, PartNumber]
type PartRule = gotable.TupleRule[State, Event, Action, PartNumber]

var Parts = gotable.TupleChart[State, Event, Action, PartNumber]{
	Name: "Parts", Fields: []string{"part", "attempt"},
	Initial: Part{Kind: "waiting", Values: []PartNumber{1, 1}},
	Configs: []Part{
		{Kind: "waiting", Values: []PartNumber{1, 1}},
		{Kind: "waiting", Values: []PartNumber{2, 2}},
	},
	Inputs: []Command{
		{Kind: "ack", Values: []PartNumber{1, 1}},
		{Kind: "ack", Values: []PartNumber{1, 2}},
		{Kind: "ack", Values: []PartNumber{2, 1}},
		{Kind: "ack", Values: []PartNumber{2, 2}},
		{Kind: "retry", Values: []PartNumber{2, 2}},
	},
	Actions: []Action{"commit"},
	Rows: []PartRule{
		{Source: "waiting", Event: "ack", When: []gotable.Compare{gotable.Equal, gotable.Equal}, Target: "waiting", Actions: []Action{"commit"}},
		{Source: "waiting", Event: "ack", When: []gotable.Compare{gotable.Different, gotable.Any}, Refuse: true},
		{Source: "waiting", Event: "ack", When: []gotable.Compare{gotable.Equal, gotable.Different}, Refuse: true},
		{Source: "waiting", Event: "retry", When: []gotable.Compare{gotable.Any, gotable.Any}, Target: "waiting", Set: []gotable.Assignment[PartNumber]{{Op: gotable.StorePayload}, {Op: gotable.StorePayload}}},
	},
}
