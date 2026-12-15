package kiosk

import "github.com/franchb/lean-go-fsm/gotable"

// Transfer has two levels of initial children. The child's explicit stay
// shadows the parent's cancellation while waiting for an acknowledgement.
var Transfer = gotable.Chart[State, Event, Action]{
	Name: "Transfer", Initial: "live", Events: []Event{"sent", "pause", "resume", "cancel"},
	Actions: []Action{"connect", "start", "send", "arm", "stop", "leave", "pauseLog", "close"},
	Nodes: []gotable.Node[State, Action]{
		{ID: "live", Initial: "transfer", Entry: []Action{"connect"}, Exit: []Action{"close"}},
		{ID: "transfer", Parent: "live", Initial: "part", History: gotable.Deep, Entry: []Action{"start"}, Exit: []Action{"leave"}},
		{ID: "part", Parent: "transfer", Initial: "sending"},
		{ID: "sending", Parent: "part", Entry: []Action{"send"}},
		{ID: "waiting", Parent: "part", Entry: []Action{"arm"}, Exit: []Action{"stop"}},
		{ID: "paused", Parent: "live"},
		{ID: "cancelled"},
	},
	Handlers: []gotable.Handler[State, Event, Action]{
		{Source: "sending", Event: "sent", Target: "waiting"},
		{Source: "transfer", Event: "pause", Target: "paused", Actions: []Action{"pauseLog"}},
		{Source: "paused", Event: "resume", Target: "transfer", Resume: true},
		{Source: "live", Event: "cancel", Target: "cancelled"},
		{Source: "waiting", Event: "cancel", Stay: true},
	},
	Properties: []gotable.Property{gotable.ActionBefore(Action("start"), Action("arm")), gotable.PerCycle(Event("resume"), gotable.AtMostOnce(Action("arm")))},
}
