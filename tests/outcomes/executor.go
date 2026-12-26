package reservation

import "github.com/franchb/lean-go-fsm/gotable"

// Executable adds a transaction boundary to the same reservation decisions.
func Executable() gotable.Table[string, string, string] {
	t := Table()
	t.Executor = &gotable.Executor[string]{Phases: []gotable.ActionPhase[string]{
		{Action: "hold", Phase: gotable.Transactional},
		{Action: "log", Phase: gotable.AfterCommit},
	}}
	return t
}
