// Package deadline binds one-shot and recurring deadlines to a state's entry and exit actions.
// Use the same persistent logical clock for entry and delivery, including after restart.
package deadline

import (
	"encoding/json"
	"errors"
	"math"

	model "github.com/franchb/lean-go-fsm/deadline/machine"
)

// ErrExhausted reports that the next activation or scheduled tick cannot fit in uint64.
var ErrExhausted = errors.New("deadline: activation or due tick exhausted")

var errConflictingActions = errors.New("deadline: arm and cancel actions must differ")

// Token identifies an activation of one deadline in one workflow instance.
type Token struct {
	Owner      string `json:"owner"`
	Activation uint64 `json:"activation"`
}

// Snapshot persists the absolute due tick and the last issued activation together.
// Commit it with the chart state before scheduling a delivery.
type Snapshot struct {
	owner string
	phase model.State
	data  model.Data
}

// New starts a previously unused deadline. Give each instance and deadline pair a stable, unique owner.
func New(owner string) Snapshot {
	return Snapshot{owner: owner, phase: model.Initial()}
}

// Owner identifies the workflow and timer even while inactive.
func (s Snapshot) Owner() string { return s.owner }

// Active reports whether the owner is still in this activation, including after consumption.
func (s Snapshot) Active() bool { return s.phase != model.StateInactive() }

// Pending returns the token and absolute due tick to schedule or recover.
func (s Snapshot) Pending() (Token, uint64, bool) {
	if s.phase != model.StateArmed() {
		return Token{}, 0, false
	}
	return Token{s.owner, s.data.Activation}, s.data.Due, true
}

// Rule maps ordered chart actions to the deadline lifecycle and expiration to a chart event.
// Delay counts ticks in the application's persistent clock. Arm and Cancel must be distinct.
type Rule[A comparable, E any] struct {
	Arm, Cancel A
	Delay       uint64
	Timeout     E
}

// Apply observes one chart step's actions in order. An exit and re-entry in the
// same step retire the old token before issuing the new one. Failure preserves the snapshot.
func (r Rule[A, E]) Apply(s Snapshot, actions []A, now uint64) (Snapshot, error) {
	if r.Arm == r.Cancel {
		return s, errConflictingActions
	}
	next := s
	for _, action := range actions {
		switch action {
		case r.Cancel:
			next.phase, next.data, _ = model.StepInput(next.phase, next.data, model.InputExit())
		case r.Arm:
			if next.Active() {
				continue
			}
			if next.data.Activation == math.MaxUint64 || r.Delay > math.MaxUint64-now {
				return s, ErrExhausted
			}
			next.phase, next.data, _ = model.StepInput(next.phase, next.data, model.InputEnter(now+r.Delay))
		}
	}
	return next, nil
}

// Deliver returns the timeout event once for a matching, due activation.
// Serialize delivery with ordinary chart dispatch and commit both state changes together.
func (r Rule[A, E]) Deliver(s Snapshot, token Token, now uint64) (Snapshot, E, bool) {
	if token.Owner == s.owner {
		phase, data, actions := model.StepInput(s.phase, s.data, model.InputDeliver(token.Activation, now))
		if len(actions) != 0 {
			s.phase, s.data = phase, data
			return s, r.Timeout, true
		}
	}
	var zero E
	return s, zero, false
}

type saved[P any] struct {
	Owner      *string `json:"owner"`
	Phase      *P      `json:"phase"`
	Activation *uint64 `json:"activation"`
	Due        *uint64 `json:"due"`
}

func (v saved[P]) complete() bool {
	return v.Owner != nil && v.Phase != nil && v.Activation != nil && v.Due != nil
}

func (s Snapshot) MarshalJSON() ([]byte, error) {
	return json.Marshal(saved[model.State]{&s.owner, &s.phase, &s.data.Activation, &s.data.Due})
}

func (s *Snapshot) UnmarshalJSON(b []byte) error {
	var v saved[model.State]
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if !v.complete() {
		return errors.New("deadline: incomplete snapshot")
	}
	if (*v.Phase != model.StateInactive() && *v.Activation == 0) || (*v.Phase != model.StateArmed() && *v.Due != 0) {
		return errors.New("deadline: inconsistent snapshot")
	}
	*s = Snapshot{*v.Owner, *v.Phase, model.Data{Activation: *v.Activation, Due: *v.Due}}
	return nil
}
