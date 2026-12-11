// Package childwork binds one asynchronous child to a state of a Go workflow.
// Begin on entry, Cancel on exit, and Report worker outcomes through the same
// serialized dispatch path. Save the resulting session before delivering effects.
package childwork

import (
	"encoding/json"
	"errors"
	"unicode/utf8"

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

// Progress is the latest accepted report for the session's attempt. Sequence
// starts at one. Completed uses the worker's units (for example, scanned bytes).
type Progress struct {
	Sequence  uint64 `json:"sequence"`
	Completed uint64 `json:"completed"`
}

// ProgressReport carries the same execution key as a terminal Result.
type ProgressReport struct {
	Key
	Progress
}

// Session is the unit of persistence. Attempt retains the last issued ID even
// after completion or cancellation. Treat a saved session as an immutable value.
type Session struct {
	Instance string      `json:"instance"`
	State    model.State `json:"state"`
	Attempt  uint64      `json:"attempt"`
	Progress Progress    `json:"progress,omitzero"`
}

// New starts a previously unused instance. Restore existing instances from storage.
func New(instance string) Session {
	return Session{Instance: instance, State: model.Initial()}
}

// MarshalJSON preserves the identity that a worker will present after restart.
// JSON string keys must be valid UTF-8 to round trip without replacement.
func (s Session) MarshalJSON() ([]byte, error) {
	if !utf8.ValidString(s.Instance) {
		return nil, errors.New("childwork: instance ID must be valid UTF-8")
	}
	type wireSession Session
	return json.Marshal(wireSession(s))
}

// UnmarshalJSON requires the state and its high-water mark together.
func (s *Session) UnmarshalJSON(data []byte) error {
	if !utf8.Valid(data) {
		return errors.New("childwork: snapshot must be valid UTF-8")
	}
	var saved struct {
		Instance *string      `json:"instance"`
		State    *model.State `json:"state"`
		Attempt  *uint64      `json:"attempt"`
		Progress *struct {
			Sequence  *uint64 `json:"sequence"`
			Completed *uint64 `json:"completed"`
		} `json:"progress"`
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
	var progress Progress
	if p := saved.Progress; p != nil {
		if p.Sequence == nil || p.Completed == nil || *p.Sequence == 0 || *saved.Attempt == 0 {
			return errors.New("childwork: progress requires an issued attempt, positive sequence and completed units")
		}
		progress = Progress{Sequence: *p.Sequence, Completed: *p.Completed}
	}
	*s = Session{Instance: *saved.Instance, State: *saved.State, Attempt: *saved.Attempt, Progress: progress}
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

// ReportProgress accepts only a newer sequence from the active child. A progress
// update emits no intents and preserves the key required to complete the attempt.
func (s Session) ReportProgress(r ProgressReport) (Session, []Intent) {
	return s.step(model.InputProgress(s.Instance == r.Instance, r.Attempt, r.Sequence, r.Completed))
}

func (s Session) step(input model.Input) (Session, []Intent) {
	next, data, effects := model.StepEffects(s.State, model.Data{Attempt: s.Attempt, Sequence: s.Progress.Sequence, Completed: s.Progress.Completed}, input)
	s.State, s.Attempt = next, data.Attempt
	s.Progress = Progress{Sequence: data.Sequence, Completed: data.Completed}
	var intents []Intent
	for _, e := range effects {
		intents = append(intents, Intent{Key: Key{Instance: s.Instance, Attempt: e.Attempt}, Action: e.Kind.String()})
	}
	return s, intents
}
