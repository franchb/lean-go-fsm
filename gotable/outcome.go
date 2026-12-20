package gotable

import "fmt"

// Outcome gives one handled transition its public business reply. Use a
// nonempty label (for example NoReply) even for intentionally silent events.
type Outcome[S, E ~string] struct {
	Source S      `json:"source"`
	Event  E      `json:"event"`
	Result string `json:"result"`
}

// Decision separates the business result from the presence of a transition.
// Result is empty only for disabled events or tables without outcomes.
type Decision[S, A ~string] struct {
	Handled bool
	Result  string
	State   S
	Actions []A
}

// Decide includes the declared outcome and preserves Step's action ordering.
func (m *Machine[S, E, A]) Decide(s S, e E) Decision[S, A] {
	target, actions, handled := m.Step(s, e)
	return Decision[S, A]{handled, m.outcomes[key[S, E]{s, e}], target, actions}
}

func (m *Machine[S, E, A]) indexOutcomes(outcomes []Outcome[S, E], rows []Row[S, E, A]) error {
	if outcomes == nil {
		return nil
	}
	if len(outcomes) == 0 {
		return fmt.Errorf("empty outcomes declaration")
	}
	m.outcomes = make(map[key[S, E]]string, len(outcomes))
	labels := make(map[string]bool)
	for _, o := range outcomes {
		k := key[S, E]{o.Source, o.Event}
		if _, ok := m.rows[k]; !ok {
			return fmt.Errorf("outcome for unhandled transition %q on %q", o.Source, o.Event)
		}
		if _, ok := m.outcomes[k]; ok {
			return fmt.Errorf("duplicate outcome for %q on %q", o.Source, o.Event)
		}
		if !validLabel(o.Result) {
			return fmt.Errorf("invalid outcome %q on %q/%q", o.Result, o.Source, o.Event)
		}
		labels[o.Result] = true
		m.outcomes[k] = o.Result
	}
	for _, row := range rows {
		if m.outcomes[key[S, E]{row.Source, row.Event}] == "" {
			return fmt.Errorf("missing outcome for %q on %q", row.Source, row.Event)
		}
	}
	// The native enum has a byte tag. Reserve one constructor for refusals.
	if len(labels) > 255 {
		return fmt.Errorf("at most 255 distinct business outcomes are supported")
	}
	return nil
}

func (m *Machine[S, E, A]) compatibleOutcomes(next *Machine[S, E, A], rows []Outcome[S, E]) error {
	for _, o := range rows {
		k := key[S, E]{o.Source, o.Event}
		if m.outcomes[k] != next.outcomes[k] {
			return fmt.Errorf("%w: outcome at %q on %q changed from %q to %q", ErrIncompatible, o.Source, o.Event, m.outcomes[k], next.outcomes[k])
		}
	}
	return nil
}
