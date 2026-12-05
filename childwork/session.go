// Package childwork binds one asynchronous child to a state of a Go workflow.
// Begin on entry, Cancel on exit, and Report worker outcomes through the same
// serialized dispatch path. Save the resulting session before delivering effects.
package childwork

import (
	"encoding/json"
	"errors"

	model "github.com/franchb/lean-go-fsm/childwork/machine"
)

// Key identifies one execution in one persistent workflow instance.
type Key struct {
	Instance string `json:"instance"`
	Attempt  uint64 `json:"attempt"`
}

// Intent is a persistable effect captured at dispatch. Action is the generated
// Lean constructor name and Key identifies the instance and attempt that emitted it.
type Intent struct {
	Key
	Action string `json:"action"`
}

// Result carries the key received by the worker, including for late reports.
type Result struct {
	Key
	Success bool `json:"success"`
}

// Session is the unit of persistence. Attempt retains the last issued ID even
// after completion or cancellation. Treat a saved session as an immutable value.
type Session struct {
	Instance string      `json:"instance"`
	State    model.State `json:"state"`
	Attempt  uint64      `json:"attempt"`
}

// New starts a previously unused instance. Restore existing instances from storage.
func New(instance string) Session {
	return Session{Instance: instance, State: model.Initial()}
}

// UnmarshalJSON requires the state and its high-water mark together.
func (s *Session) UnmarshalJSON(data []byte) error {
	var saved struct {
		Instance *string      `json:"instance"`
		State    *model.State `json:"state"`
		Attempt  *uint64      `json:"attempt"`
	}
	if err := json.Unmarshal(data, &saved); err != nil {
		return err
	}
	if saved.Instance == nil || saved.State == nil || saved.Attempt == nil {
		return errors.New("childwork: incomplete session")
	}
	if *saved.Attempt == 0 && *saved.State != model.Initial() {
		return errors.New("childwork: state requires a previously issued attempt")
	}
	*s = Session{*saved.Instance, *saved.State, *saved.Attempt}
	return nil
}

// Begin issues the next attempt. An active child or an exhausted uint64 counter
// leaves the session unchanged and emits no start effect.
func (s Session) Begin() (Session, []Intent) { return s.step(model.InputBegin()) }

// Cancel invalidates the active attempt and requests cancellation of that key.
func (s Session) Cancel() (Session, []Intent) { return s.step(model.InputCancel()) }

// OnTransition compares membership in the owning state before and after a parent
// step. For an explicit exit and re-entry of the same state, call Cancel then Begin.
func (s Session) OnTransition(wasOwner, isOwner bool) (Session, []Intent) {
	if wasOwner == isOwner {
		return s, nil
	}
	if isOwner {
		return s.Begin()
	}
	return s.Cancel()
}

// Report accepts success or failure only for the child owned by this instance.
func (s Session) Report(r Result) (Session, []Intent) {
	if r.Instance != s.Instance {
		return s, nil
	}
	if r.Success {
		return s.step(model.InputSuccess(r.Attempt))
	}
	return s.step(model.InputFailure(r.Attempt))
}

func (s Session) step(input model.Input) (Session, []Intent) {
	next, data, effects := model.StepEffects(s.State, model.Data{Attempt: s.Attempt}, input)
	s.State, s.Attempt = next, data.Attempt
	var intents []Intent
	for _, e := range effects {
		intents = append(intents, Intent{Key: Key{Instance: s.Instance, Attempt: e.Attempt}, Action: e.Kind.String()})
	}
	return s, intents
}
