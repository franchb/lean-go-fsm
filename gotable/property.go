package gotable

import (
	"fmt"
	"slices"
)

// Property describes an invariant over the entire lifetime of one machine.
// Use the constructors to bind named Go event and action constants.
type Property struct {
	Kind   string `json:"kind"`
	Action string `json:"action"`
	Event  string `json:"event,omitempty"`
	Prior  string `json:"prior,omitempty"`
}

// RequiresBefore allows action only after a strictly earlier accepted event.
func RequiresBefore[A, E ~string](action A, event E) Property {
	return Property{Kind: "requires-before", Action: string(action), Event: string(event)}
}

// NeverAfter forbids action on every dispatch following an accepted event.
// Actions on that event itself are still allowed.
func NeverAfter[A, E ~string](action A, event E) Property {
	return Property{Kind: "never-after", Action: string(action), Event: string(event)}
}

// ActionBefore requires an earlier occurrence of first whenever later is
// emitted, even when both appear in one ordered batch.
func ActionBefore[A ~string](first, later A) Property {
	return Property{Kind: "action-before", Prior: string(first), Action: string(later)}
}

// AtMostOnce counts individual action emissions since startup.
func AtMostOnce[A ~string](action A) Property {
	return Property{Kind: "at-most-once", Action: string(action)}
}

// Visit is one control state and the remembered flag for a property.
type Visit struct {
	State string
	Seen  bool
}

// Certificate contains the reachable state/flag pairs. Generated Lean
// proofs check closure independently for every state and event.
type Certificate struct {
	Rule   Property
	Visits []Visit
}

func (t Table[S, E, A]) validateRule(p Property) error {
	if !slices.Contains(t.Actions, A(p.Action)) {
		return fmt.Errorf("unknown protected action %q", p.Action)
	}
	switch p.Kind {
	case "requires-before", "never-after":
		if p.Prior != "" || !slices.Contains(t.Events, E(p.Event)) {
			return fmt.Errorf("invalid prerequisite event %q", p.Event)
		}
	case "action-before":
		if p.Event != "" || p.Prior == p.Action || !slices.Contains(t.Actions, A(p.Prior)) {
			return fmt.Errorf("invalid earlier action %q", p.Prior)
		}
	case "at-most-once":
		if p.Event != "" || p.Prior != "" {
			return fmt.Errorf("unexpected at-most-once operand")
		}
	default:
		return fmt.Errorf("unknown property %q", p.Kind)
	}
	return nil
}

// Observe actions before marking an accepted event. Startup has no event.
func advance[A ~string](p Property, seen bool, event string, actions []A) (bool, bool) {
	for _, a := range actions {
		if string(a) == p.Action {
			need := p.Kind == "requires-before" || p.Kind == "action-before"
			if seen != need {
				return seen, false
			}
			if p.Kind == "at-most-once" {
				seen = true
			}
		}
		if string(a) == p.Prior {
			seen = true
		}
	}
	return seen || (event != "" && event == p.Event), true
}

// Check explores the finite product of the machine and each monitor.
// Compile checks structural validity alone, so invalid behavior can still
// be replayed using the independent interpreter.
func (t Table[S, E, A]) Check() ([]Certificate, error) {
	m, err := t.Compile()
	if err != nil {
		return nil, err
	}
	var result []Certificate
	for i, p := range t.Properties {
		if err := t.validateRule(p); err != nil {
			return nil, fmt.Errorf("property %d: %w", i, err)
		}
		cert, err := t.checkRule(m, p)
		if err != nil {
			return nil, fmt.Errorf("property %d: %w", i, err)
		}
		result = append(result, cert)
	}
	if t.StrictCoverage {
		report, err := t.coverage(m)
		if err != nil {
			return nil, err
		}
		if err := report.RequireAll(); err != nil {
			return nil, err
		}
	}
	if _, err := t.checkProgress(m); err != nil {
		return nil, err
	}
	return result, nil
}

func (t Table[S, E, A]) checkRule(m *Machine[S, E, A], p Property) (Certificate, error) {
	initial, startup := m.Start()
	marked, ok := advance(p, false, "", startup)
	if !ok {
		return Certificate{}, &Violation{Rule: p, Initial: string(initial), Startup: names(startup), Trace: []Transition{}}
	}
	first := Visit{State: string(initial), Seen: marked}
	visits := []Visit{first}
	known := map[Visit]bool{first: true}
	parents := []predecessor{{parent: -1}}
	for i := 0; i < len(visits); i++ {
		v := visits[i]
		for _, event := range t.Events {
			next, actions, ok := m.Step(S(v.State), event)
			if !ok {
				continue
			}
			edge := Transition{v.State, string(event), string(next), names(actions)}
			marked, ok := advance(p, v.Seen, string(event), actions)
			if !ok {
				return Certificate{}, failure(p, names(startup), visits, parents, i, edge)
			}
			dest := Visit{string(next), marked}
			if !known[dest] {
				parents = append(parents, predecessor{i, edge, parents[i].depth + 1})
				known[dest] = true
				visits = append(visits, dest)
			}
		}
	}
	return Certificate{p, visits}, nil
}
