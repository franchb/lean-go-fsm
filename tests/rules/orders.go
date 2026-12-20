// Package policy declares a reusable order session.
package policy

import "github.com/franchb/lean-go-fsm/gotable"

//go:generate go run ./cmd/generate

type State string
type Event string
type Action string

const (
	Awaiting State  = "awaiting"
	Ready    State  = "ready"
	Done     State  = "done"
	Pay      Event  = "confirmPayment"
	Ship     Event  = "ship"
	Next     Event  = "newOrder"
	Cancel   Event  = "cancel"
	Dispatch Action = "dispatch"
)

type Row = gotable.Row[State, Event, Action]

var Orders = gotable.Table[State, Event, Action]{
	Name: "Orders", Initial: Awaiting, States: []State{Awaiting, Ready, Done},
	Events: []Event{Pay, Ship, Next, Cancel}, Actions: []Action{Dispatch},
	Rows: []Row{
		{Source: Awaiting, Event: Pay, Target: Ready},
		{Source: Ready, Event: Ship, Target: Done, Actions: []Action{Dispatch}},
		{Source: Done, Event: Next, Target: Awaiting},
		{Source: Ready, Event: Cancel, Target: Done},
	},
	StrictCoverage: true, FixtureLimit: 64,
	Progress: []gotable.ProgressRule{
		gotable.After(Pay, gotable.Within(1, Done)),
		gotable.After(Next, gotable.Eventually(Done)),
	},
	Properties: []gotable.Property{gotable.PerCycle(Next,
		gotable.RequiresBefore(Dispatch, Pay),
		gotable.AtMostOnce(Dispatch),
		gotable.NeverAfter(Dispatch, Cancel),
		gotable.Consumes(Dispatch, Pay, Cancel),
	)},
}
