// Command cmd declares a socket with one inherited handshake retry.
package main

import (
	"log"
	"os"

	"github.com/franchb/lean-go-fsm/gotable"
)

func main() {
	chart := gotable.Chart[string, string, string]{
		Name: "Handshake", Initial: "closed",
		Events:  []string{"connect", "ready", "restartHandshake", "handshakeTimeout", "close", "ack"},
		Actions: []string{"dial", "open", "resetHandshake", "armHandshakeTimer", "cancelHandshakeTimer", "beginClose", "release"},
		Nodes: []gotable.Node[string, string]{
			{ID: "closed"},
			{ID: "connecting"},
			{ID: "connected", Initial: "open", History: gotable.Deep, Entry: []string{"open"}, Exit: []string{"beginClose"}},
			{ID: "open", Parent: "connected"},
			{ID: "handshaking", Parent: "connected"},
			{ID: "closing"},
		},
		Handlers: []gotable.Handler[string, string, string]{
			{Source: "connected", Event: "restartHandshake", Target: "handshaking", Internal: true, Actions: []string{"resetHandshake"}},
			{Source: "closed", Event: "connect", Target: "connecting", Actions: []string{"dial"}},
			{Source: "connecting", Event: "ready", Target: "connected"},
			{Source: "handshaking", Event: "ready", Target: "open"},
			{Source: "connected", Event: "close", Target: "closing"},
			{Source: "closing", Event: "ack", Target: "closed", Actions: []string{"release"}},
		},
		Timers: []gotable.Timer[string, string, string]{
			{Owner: "handshaking", Target: "closing", Timeout: "handshakeTimeout", Delay: 10,
				Arm: "armHandshakeTimer", Cancel: "cancelHandshakeTimer"},
		},
	}
	table, err := chart.Flatten()
	if err != nil {
		log.Fatal(err)
	}
	if err := table.Write(os.Stdout); err != nil {
		log.Fatal(err)
	}
}
