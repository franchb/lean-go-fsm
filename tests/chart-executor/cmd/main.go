// Command cmd writes a transfer chart for import-go.
package main

import (
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	transfer := gotable.Chart[string, string, string]{
		Name: "Transfer", Initial: "running",
		Events:  []string{"sent", "again", "pause", "resume"},
		Actions: []string{"open", "prepare", "release", "stop", "close", "record", "send", "watch", "notifyPause"},
		Nodes: []gotable.Node[string, string]{
			{ID: "running", Initial: "part", History: gotable.Deep, Entry: []string{"open"}, Exit: []string{"close"}},
			{ID: "part", Parent: "running", Initial: "sending", Entry: []string{"prepare"}, Exit: []string{"stop"}},
			{ID: "sending", Parent: "part", Entry: []string{"send"}},
			{ID: "waiting", Parent: "part", Entry: []string{"watch"}, Exit: []string{"release"}},
			{ID: "paused", Entry: []string{"notifyPause"}},
		},
		Handlers: []gotable.Handler[string, string, string]{
			{Source: "sending", Event: "sent", Target: "waiting"},
			{Source: "waiting", Event: "again", Target: "waiting", Actions: []string{"record"}},
			{Source: "running", Event: "pause", Target: "paused", Actions: []string{"record"}},
			{Source: "paused", Event: "resume", Target: "running", Resume: true},
		},
		Executor: &gotable.Executor[string]{Phases: []gotable.ActionPhase[string]{
			{Action: "open", Phase: gotable.Transactional},
			{Action: "prepare", Phase: gotable.Transactional},
			{Action: "release", Phase: gotable.Transactional},
			{Action: "stop", Phase: gotable.Transactional},
			{Action: "close", Phase: gotable.Transactional},
			{Action: "record", Phase: gotable.Transactional},
			{Action: "send", Phase: gotable.AfterCommit},
			{Action: "watch", Phase: gotable.AfterCommit},
			{Action: "notifyPause", Phase: gotable.AfterCommit},
		}},
	}
	table, err := transfer.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
