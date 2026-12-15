// Package kiosk is a declarative Go machine. Run go generate with lean-go-fsm on PATH.
package kiosk

import "github.com/franchb/lean-go-fsm/gotable"

//go:generate go run ./cmd/generate

type State string
type Event string
type Action string

const (
	Locked  State  = "locked"
	Ready   State  = "ready"
	Open    State  = "open"
	Coin    Event  = "coin"
	Push    Event  = "push"
	Reset   Event  = "reset"
	Unknown Event  = "unknown"
	Light   Action = "light"
	Unlock  Action = "unlock"
	Audit   Action = "audit"
	Lock    Action = "lock"
)

var Kiosk = gotable.Table[State, Event, Action]{
	Name:    "Kiosk",
	States:  []State{Locked, Ready, Open},
	Initial: Ready,
	Events:  []Event{Coin, Push, Reset, Unknown},
	Actions: []Action{Light, Unlock, Audit, Lock},
	Startup: []Action{Audit, Light},
	Rows: []gotable.Row[State, Event, Action]{
		{Source: Ready, Event: Coin, Target: Open, Actions: []Action{Unlock, Audit}},
		{Source: Ready, Event: Reset, Target: Ready},
		{Source: Open, Event: Push, Target: Locked, Actions: []Action{Lock, Audit, Audit}},
		{Source: Locked, Event: Reset, Target: Ready, Actions: []Action{Light}},
	},
}
