package gotable

import (
	"fmt"
	"slices"
)

// ClosedSet requires every event from a reachable member to stay in the set.
// The transition may emit any ordered list of actions.
func ClosedSet[S ~string](states ...S) Property {
	return Property{Kind: "closed-set", States: names(states)}
}

// Absorbing requires every event from the given reachable state to preserve it.
func Absorbing[S ~string](state S) Property {
	return Property{Kind: "absorbing", States: []string{string(state)}}
}

func (t Table[S, E, A]) validateControl(p Property) error {
	if p.Action != "" || p.Prior != "" || p.Event != "" || p.Revoke != "" || p.Reset != "" {
		return fmt.Errorf("unexpected operand for %q", p.Kind)
	}
	if len(p.States) == 0 || (p.Kind == "absorbing" && len(p.States) != 1) {
		return fmt.Errorf("invalid state count for %q", p.Kind)
	}
	if _, err := inventory("property state", p.States); err != nil {
		return err
	}
	for _, state := range p.States {
		if !slices.Contains(t.States, S(state)) {
			return fmt.Errorf("unknown property state %q", state)
		}
	}
	return nil
}

// Control properties inspect the entire edge, including a refused input.
// Only accepted events can change the memory of an action rule.
func advanceStep(p Property, seen bool, edge Transition, handled bool) (bool, bool) {
	if len(p.States) != 0 {
		return seen, !slices.Contains(p.States, edge.Source) || slices.Contains(p.States, edge.Target)
	}
	if !handled {
		return seen, true
	}
	return advance(p, seen, edge.Event, edge.Actions)
}
