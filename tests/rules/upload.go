package policy

import "github.com/franchb/lean-go-fsm/gotable"

type StepGuard = gotable.GuardedHandler[State, Event, Action, PartNumber]

var Upload = gotable.GuardedChart[State, Event, Action, PartNumber]{
	Name: "Upload", Initial: "session", Fields: []string{"part", "attempt"}, InitialData: []PartNumber{1, 1}, Domain: [][]PartNumber{{1, 1}, {1, 2}},
	Nodes: []gotable.Node[State, Action]{
		{ID: "session", Initial: "idle", History: gotable.Deep, Exit: []Action{"stop"}},
		{ID: "idle", Parent: "session"}, {ID: "sending", Parent: "session", Entry: []Action{"start"}}, {ID: "paused"},
	},
	Actions: []Action{"start", "stop", "commit", "review"},
	Inputs:  []Command{{Kind: "begin", Values: []PartNumber{1, 2}}, {Kind: "ack", Values: []PartNumber{1, 1}}, {Kind: "ack", Values: []PartNumber{1, 2}}, {Kind: "ack", Values: []PartNumber{2, 2}}, {Kind: "pause", Values: []PartNumber{0, 0}}, {Kind: "resume", Values: []PartNumber{0, 0}}},
	Handlers: []StepGuard{
		{TupleRule: PartRule{Source: "idle", Event: "begin", Target: "sending", When: []gotable.Compare{gotable.Any, gotable.Any}, Set: []gotable.Assignment[PartNumber]{{Op: gotable.StorePayload}, {Op: gotable.StorePayload}}}},
		{TupleRule: PartRule{Source: "sending", Event: "ack", When: []gotable.Compare{gotable.Equal, gotable.Equal}, Actions: []Action{"commit"}}, Stay: true},
		{TupleRule: PartRule{Source: "sending", Event: "ack", When: []gotable.Compare{gotable.Equal, gotable.Different}, Refuse: true}},
		{TupleRule: PartRule{Source: "session", Event: "ack", When: []gotable.Compare{gotable.Any, gotable.Any}, Actions: []Action{"review"}}, Stay: true},
		{TupleRule: PartRule{Source: "sending", Event: "pause", Target: "paused", When: []gotable.Compare{gotable.Any, gotable.Any}}},
		{TupleRule: PartRule{Source: "paused", Event: "resume", Target: "session", When: []gotable.Compare{gotable.Any, gotable.Any}}, Resume: true},
	},
}
