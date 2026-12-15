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
	Event  string `json:"event"`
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

// Visit is one control state and the remembered event flag for a property.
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
	if p.Kind != "requires-before" && p.Kind != "never-after" {
		return fmt.Errorf("unknown property %q", p.Kind)
	}
	if !slices.Contains(t.Actions, A(p.Action)) {
		return fmt.Errorf("unknown protected action %q", p.Action)
	}
	if !slices.Contains(t.Events, E(p.Event)) {
		return fmt.Errorf("unknown prerequisite event %q", p.Event)
	}
	return nil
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
	return result, nil
}

func (t Table[S, E, A]) checkRule(m *Machine[S, E, A], p Property) (Certificate, error) {
	initial, startup := m.Start()
	allowed := func(seen bool, actions []A) bool {
		return !slices.Contains(actions, A(p.Action)) || seen == (p.Kind == "requires-before")
	}
	if !allowed(false, startup) {
		return Certificate{}, &Violation{Rule: p, Initial: string(initial), Startup: names(startup), Trace: []Transition{}}
	}
	first := Visit{State: string(initial)}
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
			if !allowed(v.Seen, actions) {
				return Certificate{}, failure(p, names(startup), visits, parents, i, edge)
			}
			dest := Visit{string(next), v.Seen || string(event) == p.Event}
			if !known[dest] {
				parents = append(parents, predecessor{i, edge, parents[i].depth + 1})
				known[dest] = true
				visits = append(visits, dest)
			}
		}
	}
	return Certificate{p, visits}, nil
}
