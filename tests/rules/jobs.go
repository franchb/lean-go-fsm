package policy

import "github.com/franchb/lean-go-fsm/gotable"

type Task = gotable.Region[State, Event, Action]

func task(name, claim string, action Action) Task {
	return Task{Name: name, Initial: "a", Final: "z", States: []State{"a", "z"}, Rows: []gotable.Proposal[State, Event, Action]{
		{Source: "a", Event: "tick", Target: "z", Claim: claim, Actions: []Action{action}},
		{Source: "a", Event: "flush", Target: "z", Actions: []Action{action}},
	}}
}

var Jobs = gotable.Parallel[State, Event, Action]{
	Name: "Jobs", Events: []Event{"tick", "flush"}, Actions: []Action{"left", "right", "audit", "joined"}, Complete: "joined",
	Regions: []Task{task("Left", "worker", "left"), task("Right", "worker", "right"), task("Audit", "", "audit")},
}
