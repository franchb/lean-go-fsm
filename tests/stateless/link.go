// Package link declares the connection used by the hierarchy importer example.
package link

import fsm "github.com/qmuntal/stateless"

//go:generate lean-go-fsm import-stateless link.go NewLink -o model
//go:generate lean-go-fsm gen model/source/StatelessNewLink.lean -o machine
func NewLink() *fsm.StateMachine {
	sm := fsm.NewStateMachine("offline")
	sm.Configure("offline").Permit("connect", "handshake")
	sm.Configure("session").Permit("disconnect", "offline")
	sm.Configure("connected").SubstateOf("session").Permit("reset", "handshake")
	sm.Configure("handshake").SubstateOf("connected").Permit("ready", "open")
	sm.Configure("open").SubstateOf("connected").
		Permit("retry", "handshake").
		Permit("reset", "offline")
	return sm
}
