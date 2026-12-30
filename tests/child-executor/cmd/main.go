// Command cmd writes a reusable handshake with one executor on the parent.
package main

import (
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

type route = gotable.Return[string, string]
type site = gotable.Call[string, string, string, string, string]

func main() {
	session := gotable.Subchart[string, string, string, string, string]{
		Name: "Session", Initial: "ready", States: []string{"ready", "enrolled", "online", "denied", "offline"},
		Child: gotable.Chart[string, string, string]{
			Initial: "active", Events: []string{"provision", "connect", "advance", "accept", "reject", "cancel"},
			Actions: []string{"open", "release", "stop", "seal", "close", "check", "notify", "resume", "deny", "revoke"},
			Nodes: []gotable.Node[string, string]{
				{ID: "active", Initial: "hello", Exit: []string{"stop"}},
				{ID: "hello", Parent: "active"},
				{ID: "proof", Parent: "active", Entry: []string{"check"}, Exit: []string{"release"}},
				{ID: "pass", Exit: []string{"seal"}},
				{ID: "fail"},
			},
			Handlers: []gotable.Handler[string, string, string]{
				{Source: "hello", Event: "cancel", Stay: true},
				{Source: "hello", Event: "advance", Target: "proof"},
				{Source: "proof", Event: "accept", Target: "pass"},
				{Source: "proof", Event: "reject", Target: "fail"},
			},
		},
		Entries: map[string]string{"fresh": "hello", "retry": "proof"},
		Exits:   map[string]string{"pass": "ok", "fail": "failed"},
		Calls: []site{
			{Site: "setup", Source: "ready", Event: "provision", Entry: "fresh", OwnerEntry: []string{"open"}, OwnerExit: []string{"close"},
				Returns:  map[string]route{"ok": {Target: "enrolled", Actions: []string{"notify"}}, "failed": {Target: "denied", Actions: []string{"deny"}}},
				Fallback: map[string]route{"cancel": {Target: "denied", Actions: []string{"revoke"}}}},
			{Site: "reconnect", Source: "ready", Event: "connect", Entry: "retry", OwnerEntry: []string{"open"}, OwnerExit: []string{"close"},
				Returns:  map[string]route{"ok": {Target: "online", Actions: []string{"resume"}}, "failed": {Target: "offline", Actions: []string{"deny"}}},
				Fallback: map[string]route{"cancel": {Target: "offline", Actions: []string{"revoke"}}}},
		},
		Executor: &gotable.Executor[string]{Phases: []gotable.ActionPhase[string]{
			{Action: "open", Phase: gotable.Transactional},
			{Action: "release", Phase: gotable.Transactional},
			{Action: "stop", Phase: gotable.Transactional},
			{Action: "seal", Phase: gotable.Transactional},
			{Action: "close", Phase: gotable.Transactional},
			{Action: "check", Phase: gotable.AfterCommit},
			{Action: "notify", Phase: gotable.AfterCommit},
			{Action: "resume", Phase: gotable.AfterCommit},
			{Action: "deny", Phase: gotable.AfterCommit},
			{Action: "revoke", Phase: gotable.AfterCommit},
		}},
	}
	table, err := session.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
