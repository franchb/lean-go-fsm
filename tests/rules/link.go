package policy

import "github.com/franchb/lean-go-fsm/gotable"

var Handshake = gotable.Timer[State, Event, Action]{Owner: "connecting", Target: "closed", Arm: "arm", Cancel: "disarm", Timeout: "expired", Delay: 10}

var Link = gotable.Chart[State, Event, Action]{
	Name: "Link", Initial: "connecting",
	Nodes:  []gotable.Node[State, Action]{{ID: "connecting", Initial: "hello"}, {ID: "hello", Parent: "connecting"}, {ID: "closed"}},
	Events: []Event{"restart", "expired", "ping"}, Actions: []Action{"arm", "disarm"},
	Handlers: []gotable.Handler[State, Event, Action]{
		{Source: "connecting", Event: "restart", Target: "connecting"},
		{Source: "hello", Event: "ping", Stay: true},
	},
	Timers: []gotable.Timer[State, Event, Action]{Handshake},
}
