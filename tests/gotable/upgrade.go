package kiosk

import (
	"slices"

	"github.com/franchb/lean-go-fsm/gotable"
)

const Decline Event = "decline"

// Candidate deliberately omits the original obligations. Upgrade must
// carry them over before accepting any added event.
func Candidate(unsafe bool) gotable.Table[State, Event, Action] {
	t := Order
	t.Properties, t.Progress, t.StrictCoverage = nil, nil, false
	t.Events = append(slices.Clone(t.Events), Decline)
	r := gotable.Row[State, Event, Action]{Source: Awaiting, Event: Decline, Target: Cancelled}
	if unsafe {
		r.Target, r.Actions = Shipped, []Action{Dispatch}
	}
	t.Rows = append(slices.Clone(t.Rows), r)
	return t
}
