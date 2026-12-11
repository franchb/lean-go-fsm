package deferqueue

import "errors"

// ScopedSnapshot binds a nonempty FIFO to one child activation. Persist it with
// the workflow state, including the activation identity used by the policy.
type ScopedSnapshot[S, E any, K comparable] struct {
	Snapshot[S, E]
	QueueOwner *K `json:"queueOwner,omitempty"`
}

// Disposition accompanies a successful dispatch. Discarded commands retain
// their admission IDs and payloads. No Step call runs for those commands.
type Disposition[E, A any] struct {
	Delivered []Delivery[E, A]
	Discarded []Command[E]
}

// ScopedPolicy applies a FIFO to one live child in a workflow. Activation
// returns a stable key while the same invocation is live and false in the
// caller. Holding may be true only in a live activation. Keys must survive a
// snapshot round trip and be fresh on each invocation, even at the same site.
type ScopedPolicy[S, E, A any, K comparable] struct {
	Policy[S, E, A]
	Activation func(S) (K, bool)
}

func (p ScopedPolicy[S, E, A, K]) Validate(s ScopedSnapshot[S, E, K]) error {
	if p.Activation == nil {
		return errors.New("missing child activation function")
	}
	if err := p.Policy.Validate(s.Snapshot); err != nil {
		return err
	}
	owner, live := p.Activation(s.State)
	if !live && p.Holding(s.State) {
		return errors.New("holding state outside a child activation")
	}
	if (len(s.Pending) != 0) != (s.QueueOwner != nil) {
		return errors.New("expected a queue owner exactly when commands are pending")
	}
	if s.QueueOwner != nil && (!live || *s.QueueOwner != owner) {
		return errors.New("deferred commands belong to a different activation")
	}
	return nil
}

// Dispatch checks the activation after the input and after every replayed
// command. Leaving the activation retires its entire remaining FIFO, including
// when one step enters another activation of the same child.
func (p ScopedPolicy[S, E, A, K]) Dispatch(s ScopedSnapshot[S, E, K], event E) (ScopedSnapshot[S, E, K], Disposition[E, A], error) {
	if err := p.Validate(s); err != nil {
		return s, Disposition[E, A]{}, err
	}
	owner, live := p.Activation(s.State)
	policy := p.Policy
	sameActivation := func(state S) bool {
		current, active := p.Activation(state)
		return live && active && current == owner
	}
	if live {
		policy.Holding = func(state S) bool { return !sameActivation(state) || p.Holding(state) }
	}

	next, delivered, err := policy.dispatch(s.Snapshot, event)
	if err != nil {
		return s, Disposition[E, A]{}, err
	}
	s = ScopedSnapshot[S, E, K]{Snapshot: next}
	result := Disposition[E, A]{Delivered: delivered}
	if len(next.Pending) != 0 {
		if sameActivation(next.State) {
			s.QueueOwner = &owner
		} else {
			result.Discarded, s.Pending = next.Pending, nil
		}
	}
	return s, result, nil
}
