// Package link declares the connection used by the hierarchy importer example.
package link

import fsm "github.com/qmuntal/stateless"

//go:generate lean-go-fsm import-stateless link.go NewLink -o model
//go:generate lean-go-fsm gen model/source/StatelessNewLink.lean -o machine
func NewLink() *fsm.StateMachine {
	sm := fsm.NewStateMachine("offline")
	sm.Configure("offline").Permit("connect", "connected").Permit("recover", "open")
	sm.Configure("session").Permit("disconnect", "offline").Ignore("heartbeat")
	sm.Configure("connected").SubstateOf("session").InitialTransition("negotiating").Permit("reset", "negotiating")
	sm.Configure("negotiating").SubstateOf("connected").InitialTransition("hello")
	sm.Configure("hello").SubstateOf("negotiating").Permit("ready", "open")
	sm.Configure("open").SubstateOf("connected").
		Ignore("disconnect").
		Permit("retry", "negotiating").
		Permit("reset", "offline")
	return sm
}
