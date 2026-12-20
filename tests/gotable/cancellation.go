package kiosk

import (
	"slices"

	"github.com/franchb/lean-go-fsm/gotable"
)

const (
	Active     State = "active"
	Cancelling State = "cancelling"
	Ack        Event = "ack"
	Inspect    Event = "inspect"
)

var Cancellation = gotable.Table[State, Event, Action]{
	Name: "Cancellation", Initial: Active, StrictCoverage: true,
	States: []State{Active, Cancelling, Cancelled}, Events: []Event{Cancel, Ack},
	Actions: []Action{Audit},
	Rows: []gotable.Row[State, Event, Action]{
		{Source: Active, Event: Cancel, Target: Cancelling, Actions: []Action{Audit}},
		{Source: Cancelling, Event: Ack, Target: Cancelled},
		{Source: Cancelled, Event: Ack, Target: Cancelled},
	},
	Properties: []gotable.Property{
		gotable.ClosedSet(Cancelling, Cancelled),
		gotable.Absorbing(Cancelled),
		gotable.Refused(Cancelled, Cancel),
	},
}

// The candidate omits its rules. The upgrade must check the new event
// against the inherited properties even when it emits no actions.
func WithInspection() gotable.Table[State, Event, Action] {
	t := Cancellation
	t.Properties = nil
	t.Events = append(slices.Clone(t.Events), Inspect)
	t.Rows = append(slices.Clone(t.Rows), gotable.Row[State, Event, Action]{
		Source: Cancelled, Event: Inspect, Target: Cancelled, Actions: []Action{Audit},
	})
	return t
}

func withSilentEdge(from State, event Event, to State) gotable.Table[State, Event, Action] {
	t := WithInspection()
	t.Properties = Cancellation.Properties
	t.Rows = append(t.Rows, gotable.Row[State, Event, Action]{Source: from, Event: event, Target: to})
	return t
}

var (
	SilentEscape = withSilentEdge(Cancelling, Inspect, Active)
	SilentCancel = withSilentEdge(Cancelled, Cancel, Cancelled)
)
