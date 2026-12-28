package gotable

import (
	"fmt"
	"slices"
)

// Phase identifies which side of the application's commit runs an action.
type Phase string

const (
	Transactional Phase = "transactional"
	AfterCommit   Phase = "afterCommit"
)

// ActionPhase places every occurrence of Action in the same phase.
type ActionPhase[A ~string] struct {
	Action A     `json:"action"`
	Phase  Phase `json:"phase"`
}

// Executor opts a flat table or chart into typed command dispatch. List each declared
// action once, including those unused by reachable transitions.
type Executor[A ~string] struct {
	Phases []ActionPhase[A] `json:"phases"`
}

func (t Table[S, E, A]) checkExecutor(actions map[A]bool) error {
	if t.Executor == nil {
		return nil
	}
	if t.Calls != nil || t.Requests != nil || t.Parallel != nil || t.Data != nil ||
		t.Hierarchy != nil && len(t.Hierarchy.Nodes) == 0 {
		return fmt.Errorf("executor requires a flat table or chart with plain action constructors")
	}
	if l := t.Hierarchy; l != nil && l.Guards != nil {
		if err := l.checkGuardLayout(); err != nil {
			return err
		}
	}
	if t.Hierarchy == nil && len(t.Startup) != 0 {
		return fmt.Errorf("flat executor supports event commands only, found startup actions")
	}
	phases, err := t.Executor.index(actions)
	if err != nil {
		return err
	}
	for _, a := range t.Actions {
		if phases[a] == "" {
			return fmt.Errorf("missing phase for action %q", a)
		}
	}
	return t.checkLifecycleOrder(phases)
}

func (t Table[S, E, A]) checkLifecycleOrder(phases map[A]Phase) error {
	if err := checkPhaseOrder(t.Startup, phases); err != nil {
		return fmt.Errorf("startup entering %q: %w", t.Initial, err)
	}
	for _, row := range t.Rows {
		if err := checkPhaseOrder(row.Actions, phases); err != nil {
			if t.Hierarchy != nil {
				return fmt.Errorf("chart path %q, %q on %q entering %q: %w",
					t.chartWitness(row), row.Source, row.Event, row.Target, err)
			}
			return fmt.Errorf("%q on %q: %w", row.Source, row.Event, err)
		}
	}
	return nil
}

func checkPhaseOrder[A ~string](actions []A, phases map[A]Phase) error {
	for i := 1; i < len(actions); i++ {
		if phases[actions[i-1]] == AfterCommit && phases[actions[i]] == Transactional {
			return fmt.Errorf("transactional action %q at occurrence %d follows afterCommit action %q in %q",
				actions[i], i+1, actions[i-1], actions)
		}
	}
	return nil
}

// Chart expansion emits rows in breadth-first order. On failure, reconstruct
// the path to this particular history configuration before reporting the event.
func (t Table[S, E, A]) chartWitness(bad Row[S, E, A]) []E {
	parent := map[S]Row[S, E, A]{t.Initial: {}}
	for _, row := range t.Rows {
		_, reached := parent[row.Source]
		if _, seen := parent[row.Target]; reached && !seen {
			parent[row.Target] = row
		}
	}
	events := []E{bad.Event}
	for s := bad.Source; s != t.Initial; {
		row, ok := parent[s]
		if !ok {
			return nil // Noncanonical rows in an invalid import.
		}
		events = append(events, row.Event)
		s = row.Source
	}
	slices.Reverse(events)
	return events
}

func (e *Executor[A]) index(actions map[A]bool) (map[A]Phase, error) {
	phases := make(map[A]Phase, len(actions))
	for _, p := range e.Phases {
		switch {
		case !actions[p.Action]:
			return nil, fmt.Errorf("phase for unknown action %q", p.Action)
		case phases[p.Action] != "":
			return nil, fmt.Errorf("duplicate phase for action %q", p.Action)
		case p.Phase != Transactional && p.Phase != AfterCommit:
			return nil, fmt.Errorf("unknown phase %q for action %q", p.Phase, p.Action)
		}
		phases[p.Action] = p.Phase
	}
	return phases, nil
}

func (e *Executor[A]) declaration() *Executor[string] {
	if e == nil {
		return nil
	}
	d := &Executor[string]{}
	for _, p := range e.Phases {
		d.Phases = append(d.Phases, ActionPhase[string]{string(p.Action), p.Phase})
	}
	return d
}

func (e *Executor[A]) compatible(next *Executor[A]) error {
	if e == nil {
		return nil
	}
	if next == nil {
		return fmt.Errorf("%w: removed executor", ErrIncompatible)
	}
	phases := make(map[A]Phase)
	for _, p := range next.Phases {
		phases[p.Action] = p.Phase
	}
	for _, p := range e.Phases {
		if phases[p.Action] != p.Phase {
			return fmt.Errorf("%w: changed phase for action %q", ErrIncompatible, p.Action)
		}
	}
	return nil
}
