package policy

import "github.com/franchb/lean-go-fsm/gotable"

type AttemptID string

var Attempts = gotable.Requests[AttemptID]{Name: "Attempts", IDs: []AttemptID{"A", "B"}}
