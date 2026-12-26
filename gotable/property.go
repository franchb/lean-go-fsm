package gotable

import (
	"fmt"
	"slices"
)

// Property describes an invariant over the entire lifetime of one machine.
// Use the constructors to bind named Go state, event and action constants.
type Property struct {
	Result *string    `json:"result,omitempty"`
	Kind   string     `json:"kind"`
	States []string   `json:"states,omitempty"`
	Action string     `json:"action,omitempty"`
	Event  string     `json:"event,omitempty"`
	Prior  string     `json:"prior,omitempty"`
	Revoke string     `json:"revoke,omitempty"`
	Reset  string     `json:"reset,omitempty"`
	Rules  []Property `json:"rules,omitempty"`
}

// PerCycle starts the enclosed rules afresh before the actions of each
// accepted boundary. Unhandled events do not change the cycle.
func PerCycle[E ~string](boundary E, rules ...Property) Property {
	return Property{Kind: "per-cycle", Reset: string(boundary), Rules: slices.Clone(rules)}
}

// Each elementary rule has its own independent monitor and proof.
func expandRules(input []Property) ([]Property, error) {
	var out []Property
	for _, p := range input {
		if p.Kind != "per-cycle" {
			if len(p.Rules) > 0 {
				return nil, fmt.Errorf("unexpected nested rules for %q", p.Kind)
			}
			out = append(out, p)
			continue
		}
		if p.Result != nil || p.Reset == "" || len(p.Rules) == 0 || len(p.States) != 0 || p.Event != "" || p.Action != "" || p.Prior != "" || p.Revoke != "" {
			return nil, fmt.Errorf("invalid cycle declaration")
		}
		for _, rule := range p.Rules {
			if rule.Reset != "" || rule.Kind == "per-cycle" || len(rule.Rules) != 0 {
				return nil, fmt.Errorf("nested property scopes are not supported")
			}
			rule.Reset = p.Reset
			out = append(out, rule)
		}
	}
	return out, nil
}

// Consumes permits one action after an accepted grant. Repeated grants
// replace the permission. Revocation takes effect before its own actions.
func Consumes[A, E ~string](action A, grant, revoke E) Property {
	return Property{Kind: "consumes", Action: string(action), Event: string(grant), Revoke: string(revoke)}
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
	if err := t.validateResultRule(p); err != nil {
		return err
	}
	switch p.Kind {
	case "closed-set", "absorbing", "refused":
		return t.validateControl(p)
	}
	if len(p.States) != 0 {
		return fmt.Errorf("unexpected state operands for %q", p.Kind)
	}
	if p.Reset != "" && !slices.Contains(t.Events, E(p.Reset)) {
		return fmt.Errorf("unknown cycle event %q", p.Reset)
	}
	if !slices.Contains(t.Actions, A(p.Action)) {
		return fmt.Errorf("unknown protected action %q", p.Action)
	}
	if p.Kind != "consumes" && p.Revoke != "" {
		return fmt.Errorf("unexpected revoke event %q", p.Revoke)
	}
	return t.validateOperands(p)
}

func (t Table[S, E, A]) validateOperands(p Property) error {
	switch p.Kind {
	case "consumes":
		if p.Revoke == p.Event || !slices.Contains(t.Events, E(p.Revoke)) {
			return fmt.Errorf("invalid revoke event %q", p.Revoke)
		}
		fallthrough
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
	if p.Reset != "" && event == p.Reset {
		seen = false
	}
	if p.Kind == "consumes" {
		return spend(p, seen, event, actions)
	}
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

func spend[A ~string](p Property, available bool, event string, actions []A) (bool, bool) {
	if event == p.Revoke {
		available = false
	}
	for _, a := range actions {
		if string(a) != p.Action {
			continue
		}
		if !available {
			return false, false
		}
		available = false
	}
	return available || event == p.Event, true
}

// Check explores the finite product of the machine and each monitor.
// Compile checks structural validity alone, so invalid behavior can still
// be replayed using the independent interpreter.
func (t Table[S, E, A]) Check() ([]Certificate, error) {
	m, err := t.Compile()
	if err != nil {
		return nil, err
	}
	rules, err := expandRules(t.Properties)
	if err != nil {
		return nil, err
	}
	var result []Certificate
	for i, p := range rules {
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
			next, actions, handled := m.Step(S(v.State), event)
			edge := Transition{v.State, string(event), string(next), names(actions)}
			marked, ok := advanceStep(p, v.Seen, edge, handled, m.outcomes[key[S, E]{S(v.State), event}])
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

func (t Table[S, E, A]) validateResultRule(p Property) error {
	if p.Result != nil {
		if p.Kind != "consumes" && p.Kind != "requires-before" && p.Kind != "never-after" {
			return fmt.Errorf("unexpected result qualifier on %q", p.Kind)
		}
		if err := t.validateOutcome(p.Event, *p.Result); err != nil {
			return err
		}
	}
	return nil
}
