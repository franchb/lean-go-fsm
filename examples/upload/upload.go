// Package upload drives the extracted resumable-upload protocol. The caller persists
// snapshots and delivers the returned actions. This adapter is tested in Go.
package upload

import (
	"encoding/json"
	"fmt"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// Session is the control configuration, including shallow history, together with
// the pending part and the last accepted attempt identifier.
type Session struct {
	State machine.State
	Data  machine.Data
}

func Start() (Session, []machine.Action) {
	state, actions := machine.Start()
	return Session{State: state}, actions
}

// Apply returns the proposed next session so storage can commit it with its actions.
func (s Session) Apply(input machine.Input) (Session, []machine.Action) {
	state, data, actions := machine.StepInput(s.State, s.Data, input)
	return Session{state, data}, actions
}

type snapshot struct {
	State   *machine.State `json:"control"`
	Part    *uint32        `json:"part"`
	Attempt *uint64        `json:"attempt"`
}

func (s Session) MarshalJSON() ([]byte, error) {
	return json.Marshal(snapshot{&s.State, &s.Data.Part, &s.Data.Attempt})
}

// UnmarshalJSON restores a complete snapshot without executing entry actions.
func (s *Session) UnmarshalJSON(b []byte) error {
	var wire snapshot
	if err := json.Unmarshal(b, &wire); err != nil {
		return err
	}
	if wire.State == nil || wire.Part == nil || wire.Attempt == nil {
		return fmt.Errorf("incomplete upload snapshot")
	}
	*s = Session{*wire.State, machine.Data{Part: *wire.Part, Attempt: *wire.Attempt}}
	return nil
}
