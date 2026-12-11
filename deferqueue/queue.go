// Package deferqueue holds selected inputs while a machine is in a designated
// state. Dispatch proposes a single snapshot for the input and its FIFO replay.
package deferqueue

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

// ErrFull rejects a deferrable input when the holding state's queue is full.
var ErrFull = errors.New("deferred command queue is full")

// ErrIDExhausted rejects admission after the final uint64 ID.
var ErrIDExhausted = errors.New("deferred command admission IDs exhausted")

// Command keeps the admission ID with the original event and payload.
type Command[E any] struct {
	ID    uint64 `json:"id"`
	Event E      `json:"event"`
}

// Snapshot is the unit of persistence. Start with only State populated.
// Provide a round-trip codec for the application's state and event types.
type Snapshot[S, E any] struct {
	State   S            `json:"state"`
	LastID  uint64       `json:"lastID"`
	Pending []Command[E] `json:"pending,omitempty"`
}

// Delivery records a consumed command, including one that emitted no actions.
type Delivery[E, A any] struct {
	Command[E]
	Actions []A
}

// Policy defers selected events while Holding is true. Step and both predicates
// must be pure. Treat reference data inside states, events and actions as immutable.
type Policy[S, E, A any] struct {
	Capacity   int
	Holding    func(S) bool
	Deferrable func(E) bool
	Step       func(S, E) (S, []A)
}

// Validate checks that a restored queue can resume under this policy.
func (p Policy[S, E, A]) Validate(s Snapshot[S, E]) error {
	if p.Capacity < 0 || p.Holding == nil || p.Deferrable == nil || p.Step == nil {
		return errors.New("invalid deferral policy")
	}
	if len(s.Pending) > p.Capacity {
		return fmt.Errorf("restored queue length %d exceeds capacity %d", len(s.Pending), p.Capacity)
	}
	if len(s.Pending) > 0 && !p.Holding(s.State) {
		return errors.New("pending commands outside the holding state")
	}
	var prev uint64
	for _, c := range s.Pending {
		if c.ID <= prev || c.ID > s.LastID || !p.Deferrable(c.Event) {
			return fmt.Errorf("invalid deferred command at admission ID %d", c.ID)
		}
		prev = c.ID
	}
	return nil
}

// Dispatch assigns one ID to an accepted event. A deferred event produces no
// deliveries. Other events step the machine and then replay the pending queue
// oldest first, stopping if a replayed command re-enters the holding state.
// On error the caller receives its original snapshot and no deliveries.
// Serialize dispatch and commit the proposed snapshot before executing actions.
func (p Policy[S, E, A]) Dispatch(s Snapshot[S, E], event E) (Snapshot[S, E], []Delivery[E, A], error) {
	if err := p.Validate(s); err != nil {
		return s, nil, err
	}
	return p.dispatch(s, event)
}

// dispatch starts with a validated snapshot and applies this replay predicate.
func (p Policy[S, E, A]) dispatch(s Snapshot[S, E], event E) (Snapshot[S, E], []Delivery[E, A], error) {
	hold := p.Holding(s.State) && p.Deferrable(event)
	if hold && len(s.Pending) == p.Capacity {
		return s, nil, ErrFull
	}
	if s.LastID == math.MaxUint64 {
		return s, nil, ErrIDExhausted
	}
	s.LastID++
	command := Command[E]{ID: s.LastID, Event: event}
	if hold {
		s.Pending = append(slices.Clip(s.Pending), command)
		return s, nil, nil
	}

	var deliveries []Delivery[E, A]
	for {
		next, actions := p.Step(s.State, command.Event)
		s.State = next
		deliveries = append(deliveries, Delivery[E, A]{command, slices.Clone(actions)})
		if len(s.Pending) == 0 || p.Holding(next) {
			// Let the caller retain the new snapshot independently of the old queue.
			s.Pending = slices.Clone(s.Pending)
			return s, deliveries, nil
		}
		command, s.Pending = s.Pending[0], s.Pending[1:]
	}
}
