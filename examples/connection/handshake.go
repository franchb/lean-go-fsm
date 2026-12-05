// Package connection demonstrates a persisted, state-owned handshake deadline.
package connection

import (
	"encoding/json"
	"errors"

	"github.com/franchb/lean-go-fsm/deadline"
	model "github.com/franchb/lean-go-fsm/examples/connection/machine"
)

// The connection clock counts seconds from a fixed epoch shared by its workers.
var handshake = deadline.Rule[model.Action, model.Event]{
	Arm: model.ActionArmHandshakeTimer(), Cancel: model.ActionCancelHandshakeTimer(),
	Delay: 10, Timeout: model.EventClose(),
}

// Session is the unit of persistence and serialized dispatch for one connection.
type Session struct {
	State     model.State       `json:"state"`
	Handshake deadline.Snapshot `json:"handshake"`
}

func New(id string) Session {
	return Session{model.Initial(), deadline.New(id + "/handshake")}
}

func (s Session) Dispatch(event model.Event, now uint64) (Session, []model.Action, error) {
	state, actions := model.Step(s.State, event)
	timer, err := handshake.Apply(s.Handshake, actions, now)
	if err != nil {
		return s, nil, err
	}
	return Session{state, timer}, actions, nil
}

// Deliver advances the chart only when its current handshake consumes the token.
func (s Session) Deliver(token deadline.Token, now uint64) (Session, []model.Action, error) {
	timer, event, fired := handshake.Deliver(s.Handshake, token, now)
	if !fired {
		return s, nil, nil
	}
	next := Session{s.State, timer}
	return next.Dispatch(event, now)
}

// UnmarshalJSON restores the chart and its owned deadline as a single snapshot.
func (s *Session) UnmarshalJSON(b []byte) error {
	var saved struct {
		State     *model.State       `json:"state"`
		Handshake *deadline.Snapshot `json:"handshake"`
	}
	if err := json.Unmarshal(b, &saved); err != nil {
		return err
	}
	if saved.State == nil || saved.Handshake == nil {
		return errors.New("connection: incomplete session")
	}
	_, _, armed := saved.Handshake.Pending()
	owns := model.InState(*saved.State, model.NodeHandshaking())
	if owns != armed || owns != saved.Handshake.Active() {
		return errors.New("connection: handshake deadline disagrees with chart state")
	}
	*s = Session{*saved.State, *saved.Handshake}
	return nil
}
