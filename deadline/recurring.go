package deadline

import (
	"encoding/json"
	"errors"

	model "github.com/franchb/lean-go-fsm/deadline/recurring/machine"
)

// Occurrence identifies one scheduled tick in one owner's activation.
type Occurrence struct {
	Token
	Due uint64 `json:"due"`
}

// RecurringSnapshot persists the next due tick, fixed period, and last issued activation.
type RecurringSnapshot struct {
	owner string
	phase model.State
	data  model.Data
}

// NewRecurring starts a recurring deadline. Give each instance and deadline pair a stable, unique owner.
func NewRecurring(owner string) RecurringSnapshot {
	return RecurringSnapshot{owner: owner, phase: model.Initial()}
}

// Pending returns the occurrence to schedule, including its absolute due tick.
func (s RecurringSnapshot) Pending() (Occurrence, bool) {
	if s.phase != model.StateArmed() {
		return Occurrence{}, false
	}
	return Occurrence{Token{s.owner, s.data.Activation}, s.data.Due}, true
}

// RecurringRule maps ordered chart actions to entry and exit and a due occurrence to a chart event.
// Period is captured on entry in units of the application's persistent clock.
type RecurringRule[A comparable, E any] struct {
	Arm, Cancel A
	Period      uint64
	Tick        E
}

func (s RecurringSnapshot) step(input model.Input) (RecurringSnapshot, bool, error) {
	phase, data, actions := model.StepInput(s.phase, s.data, input)
	if len(actions) > 0 {
		switch actions[0] {
		case model.ActionOverflow():
			return s, false, ErrExhausted
		case model.ActionBadPeriod():
			return s, false, errors.New("deadline: recurring period must be positive")
		case model.ActionTick():
			return RecurringSnapshot{s.owner, phase, data}, true, nil
		}
	}
	return RecurringSnapshot{s.owner, phase, data}, false, nil
}

// Apply observes one chart step's actions in order. Failure preserves the original snapshot.
func (r RecurringRule[A, E]) Apply(s RecurringSnapshot, actions []A, now uint64) (RecurringSnapshot, error) {
	if r.Arm == r.Cancel {
		return s, errConflictingActions
	}
	next := s
	for _, action := range actions {
		var input model.Input
		switch action {
		case r.Arm:
			input = model.InputEnter(now, r.Period)
		case r.Cancel:
			input = model.InputExit()
		default:
			continue
		}
		var err error
		next, _, err = next.step(input)
		if err != nil {
			return s, err
		}
	}
	return next, nil
}

// Deliver coalesces all due ticks into one event and advances to the first future
// point on the original cadence. An unrepresentable next tick returns ErrExhausted
// with the original snapshot and no event. Serialize delivery with chart dispatch.
func (r RecurringRule[A, E]) Deliver(s RecurringSnapshot, occurrence Occurrence, now uint64) (RecurringSnapshot, E, bool, error) {
	var zero E
	if occurrence.Owner != s.owner {
		return s, zero, false, nil
	}
	next, fired, err := s.step(model.InputDeliver(occurrence.Activation, occurrence.Due, now))
	if fired {
		return next, r.Tick, true, nil
	}
	return next, zero, false, err
}

type recurringSaved struct {
	saved[model.State]
	Period *uint64 `json:"period"`
}

func (s RecurringSnapshot) MarshalJSON() ([]byte, error) {
	fields := saved[model.State]{&s.owner, &s.phase, &s.data.Activation, &s.data.Due}
	return json.Marshal(recurringSaved{fields, &s.data.Period})
}

func (s *RecurringSnapshot) UnmarshalJSON(b []byte) error {
	var v recurringSaved
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	if !v.complete() || v.Period == nil {
		return errors.New("deadline: incomplete recurring snapshot")
	}
	if *v.Phase == model.StateArmed() {
		if *v.Activation == 0 || *v.Period == 0 || *v.Due < *v.Period {
			return errors.New("deadline: inconsistent armed recurring snapshot")
		}
	} else if *v.Due != 0 || *v.Period != 0 {
		return errors.New("deadline: inactive recurring deadline has a schedule")
	}
	*s = RecurringSnapshot{*v.Owner, *v.Phase, model.Data{Activation: *v.Activation, Due: *v.Due, Period: *v.Period}}
	return nil
}
