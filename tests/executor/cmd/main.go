// Command cmd writes the cancellation declaration for import-go.
package main

import (
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	table := gotable.Table[string, string, string]{
		Name: "Cancellation", Initial: "active",
		States:  []string{"active", "cancelling", "cancelled"},
		Events:  []string{"cancel", "retry", "ack", "bulk"},
		Actions: []string{"suspendAccess", "removeShares", "recordCancellation", "recordConfirmation", "notifyProvider", "notifyOwner"},
		Rows: []gotable.Row[string, string, string]{
			{Source: "active", Event: "cancel", Target: "cancelling", Actions: []string{"suspendAccess", "removeShares", "recordCancellation", "notifyProvider"}},
			{Source: "cancelling", Event: "retry", Target: "cancelling", Actions: []string{"notifyProvider"}},
			{Source: "cancelling", Event: "ack", Target: "cancelled", Actions: []string{"recordConfirmation"}},
			{Source: "cancelled", Event: "ack", Target: "cancelled"},
			// An intentional repeat and a second delivery make occurrence and suffix checks observable.
			{Source: "active", Event: "bulk", Target: "cancelling", Actions: []string{"suspendAccess", "removeShares", "removeShares", "recordCancellation", "notifyProvider", "notifyOwner"}},
		},
		Properties: []gotable.Property{gotable.ActionBefore("suspendAccess", "notifyProvider")},
		Progress:   []gotable.ProgressRule{gotable.Within(1, "cancelling")},
		Executor: &gotable.Executor[string]{Phases: []gotable.ActionPhase[string]{
			{Action: "suspendAccess", Phase: gotable.Transactional},
			{Action: "removeShares", Phase: gotable.Transactional},
			{Action: "recordCancellation", Phase: gotable.Transactional},
			{Action: "recordConfirmation", Phase: gotable.Transactional},
			{Action: "notifyProvider", Phase: gotable.AfterCommit},
			{Action: "notifyOwner", Phase: gotable.AfterCommit},
		}},
	}
	if len(os.Args) == 2 && os.Args[1] == "upgrade" {
		table.Events = append(table.Events, "archive")
		table.Rows = append(table.Rows, gotable.Row[string, string, string]{Source: "cancelled", Event: "archive", Target: "cancelled", Actions: []string{"notifyOwner"}})
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
