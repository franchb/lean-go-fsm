// Command cmd binds the upload chart to an application transaction.
package main

import (
	"flag"
	"log"
	"os"
	"slices"

	"example.org/policy"
	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	trace := flag.Bool("trace", false, "write the guard explanation package")
	flag.Parse()

	// Add a local write to begin, before the sending leaf's external entry.
	upload := policy.Upload
	upload.Actions = append(slices.Clone(upload.Actions), "record")
	upload.Handlers = slices.Clone(upload.Handlers)
	upload.Handlers[0].Actions = []policy.Action{"record"}
	upload.Executor = &gotable.Executor[policy.Action]{Phases: []gotable.ActionPhase[policy.Action]{
		{Action: "record", Phase: gotable.Transactional},
		{Action: "commit", Phase: gotable.Transactional},
		{Action: "stop", Phase: gotable.Transactional},
		{Action: "start", Phase: gotable.AfterCommit},
		{Action: "review", Phase: gotable.AfterCommit},
	}}
	if *trace {
		if err := upload.WriteGuardTrace(os.Stdout, "trace", "example.org/guard-executor/machine"); err != nil {
			log.Fatal(err)
		}
		return
	}
	table, err := upload.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
