// Command compat is a standalone checkpoint reader built as old and new binaries.
package main

import (
	"encoding/json"
	"errors"
	"os"
	"slices"

	"github.com/franchb/lean-go-fsm/migration"
)

var version = "old"

func main() {
	var request struct {
		Snapshot []byte
		Journal  []string
	}
	if err := json.NewDecoder(os.Stdin).Decode(&request); err != nil {
		panic(err)
	}
	var v migration.View
	if err := json.Unmarshal(request.Snapshot, &v); err != nil || v.State != "Job.State.Waiting" {
		os.Exit(2)
	}
	if version != "old" {
		v.State = "Job.State.Pending"
	}
	if version == "timer" {
		v.Timers[1].Generation++
	}
	views := []migration.View{v}
	for _, op := range request.Journal {
		switch op {
		case "consume":
			id := v.Pending[0]
			v.Pending = v.Pending[1:]
			v.Version++
			reply := "ok"
			if version == "reply" {
				reply = "rejected"
			}
			v.Receipts = append(slices.Clone(v.Receipts), id+"/"+reply)
			v.Intents = append(slices.Clone(v.Intents), id+"/send")
			v.State = "Job.State.Sent"
		case "expire":
			v.Fired = append(slices.Clone(v.Fired), v.Timers[0])
			v.Timers = v.Timers[1:]
		default:
			panic(errors.New("unsupported entry"))
		}
		views = append(views, v)
	}
	if err := json.NewEncoder(os.Stdout).Encode(views); err != nil {
		panic(err)
	}
}
