package policy

import "github.com/franchb/lean-go-fsm/gotable"

type Port string
type Outcome string
type Site = gotable.Call[State, Event, Action, Port, Outcome]
type Destination = gotable.Return[State, Action]

var Shared = gotable.Subchart[State, Event, Action, Port, Outcome]{
	Name: "Shared", Initial: "ready", States: []State{"ready", "online", "enrolled", "offline", "denied"},
	Child: gotable.Chart[State, Event, Action]{
		Initial: "active", Events: []Event{"provision", "connect", "advance", "accept", "reject", "cancel"},
		Actions: []Action{"open", "check", "stop", "close", "notify", "resume"},
		Nodes:   []gotable.Node[State, Action]{{ID: "active", Initial: "hello", Exit: []Action{"stop"}}, {ID: "hello", Parent: "active"}, {ID: "proof", Parent: "active", Entry: []Action{"check"}}, {ID: "pass"}, {ID: "fail"}},
		Handlers: []gotable.Handler[State, Event, Action]{
			{Source: "hello", Event: "advance", Target: "proof"},
			{Source: "hello", Event: "cancel", Stay: true},
			{Source: "proof", Event: "accept", Target: "pass"},
			{Source: "proof", Event: "reject", Target: "fail"},
		},
	},
	Entries: map[Port]State{"fresh": "hello", "retry": "proof"},
	Exits:   map[State]Outcome{"pass": "ok", "fail": "failed"},
	Calls: []Site{
		{Site: "setup", Source: "ready", Event: "provision", Entry: "fresh", OwnerEntry: []Action{"open"}, OwnerExit: []Action{"close"},
			Returns:  map[Outcome]Destination{"ok": {Target: "enrolled", Actions: []Action{"notify"}}, "failed": {Target: "denied"}},
			Fallback: map[Event]Destination{"cancel": {Target: "denied"}}},
		{Site: "reconnect", Source: "ready", Event: "connect", Entry: "retry", OwnerEntry: []Action{"open"}, OwnerExit: []Action{"close"},
			Returns:  map[Outcome]Destination{"ok": {Target: "online", Actions: []Action{"resume"}}, "failed": {Target: "offline"}},
			Fallback: map[Event]Destination{"cancel": {Target: "offline"}}},
	},
}
