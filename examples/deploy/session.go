// Package deploy persists a staged release whose promotion waits for an
// external approval. The transition rules come from the generated machine; this
// hand-written wrapper and its JSON codec are outside the Lean proof boundary.
package deploy

import (
	"encoding/json"
	"errors"

	model "github.com/franchb/lean-go-fsm/examples/deploy/machine"
)

// Session is the unit of persistence: the control state, the last issued hold
// token, and whether that hold still awaits a decision. A pending hold keeps
// the release in Staged. Treat a saved session as an immutable value.
type Session struct {
	State model.State
	Data  model.Data
}

// New starts a release that has never been promoted.
func New() Session { return Session{State: model.Initial()} }

// Held returns the token of the pending hold, if any. Send it with the
// approval request and pass it back in InputApprove or InputCancel.
func (s Session) Held() (uint64, bool) {
	return s.Data.Attempt, s.Data.Pending
}

// Explain reports the model's rejection reason with the full typed result.
func (s Session) Explain(input model.Input) model.InputExplanation {
	return model.ExplainInput(s.State, s.Data, input)
}

// Step applies one command and returns effects bound to the hold token current
// at emission. Its signature fits runner.New, so a save hook persists the
// pending hold together with the effects before they are delivered.
func Step(s Session, input model.Input) (Session, []model.Effect) {
	state, data, effects := model.StepEffects(s.State, s.Data, input)
	return Session{state, data}, effects
}

type saved struct {
	State   *model.State `json:"state"`
	Attempt *uint64      `json:"attempt"`
	Pending *bool        `json:"pending"`
}

// MarshalJSON writes the state snapshot, token and pending flag together.
func (s Session) MarshalJSON() ([]byte, error) {
	return json.Marshal(saved{&s.State, &s.Data.Attempt, &s.Data.Pending})
}

// UnmarshalJSON requires every field and rejects a pending hold outside Staged
// or one without an issued token.
func (s *Session) UnmarshalJSON(b []byte) error {
	var v saved
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if v.State == nil || v.Attempt == nil || v.Pending == nil {
		return errors.New("deploy: incomplete session")
	}
	if *v.Pending && (*v.State != model.StateStaged() || *v.Attempt == 0) {
		return errors.New("deploy: pending hold requires Staged and an issued token")
	}
	*s = Session{*v.State, model.Data{Attempt: *v.Attempt, Pending: *v.Pending}}
	return nil
}
