package gotable

import (
	"errors"
	"fmt"
	"slices"
)

// Reachability records one shortest path from startup. A zero-event witness
// is valid for the initial state and actions emitted during initialization.
type Reachability struct {
	Name      string   `json:"name"`
	Reachable bool     `json:"reachable"`
	Events    []string `json:"events"`
}

type Gap struct {
	Property int    `json:"property"`
	Missing  string `json:"missing"`
	Name     string `json:"name"`
}

// CoverageReport preserves declaration order, including unreachable labels.
type CoverageReport struct {
	States  []Reachability `json:"states"`
	Events  []Reachability `json:"events"`
	Actions []Reachability `json:"actions"`
	Vacuous []Gap          `json:"vacuous"`
}

var ErrUncovered = errors.New("unreachable declaration")

// RequireAll rejects even unused declarations outside the property set.
func (r CoverageReport) RequireAll() error {
	for _, category := range []struct {
		kind    string
		entries []Reachability
	}{
		{"state", r.States}, {"event", r.Events}, {"action", r.Actions},
	} {
		for _, v := range category.entries {
			if !v.Reachable {
				return fmt.Errorf("%w: %s %q", ErrUncovered, category.kind, v.Name)
			}
		}
	}
	return nil
}

func reportPaths[T ~string](labels []T, paths map[string][]string) []Reachability {
	entries := make([]Reachability, len(labels))
	for i, name := range labels {
		path, ok := paths[string(name)]
		entries[i] = Reachability{string(name), ok, slices.Clone(path)}
	}
	return entries
}

func recordActions[A ~string](paths map[string][]string, actions []A, path []string) {
	for _, a := range actions {
		if _, ok := paths[string(a)]; !ok {
			paths[string(a)] = path
		}
	}
}

// Coverage explores accepted rows, including explicit silent loops. Refusals
// cannot witness an event. This is independent of whether the rules pass.
func (t Table[S, E, A]) Coverage() (CoverageReport, error) {
	m, err := t.Compile()
	if err != nil {
		return CoverageReport{}, err
	}
	return t.coverage(m)
}

func (t Table[S, E, A]) coverage(m *Machine[S, E, A]) (CoverageReport, error) {
	initial, startup := m.Start()
	states := map[string][]string{string(initial): {}}
	events, actions := map[string][]string{}, map[string][]string{}
	recordActions(actions, startup, []string{})
	queue := []S{initial}
	for i := 0; i < len(queue); i++ {
		s := queue[i]
		for _, e := range t.Events {
			next, emitted, ok := m.Step(s, e)
			if !ok {
				continue
			}
			path := append(slices.Clone(states[string(s)]), string(e))
			if _, seen := events[string(e)]; !seen {
				events[string(e)] = path
			}
			recordActions(actions, emitted, path)
			if _, seen := states[string(next)]; !seen {
				states[string(next)] = path
				queue = append(queue, next)
			}
		}
	}
	r := CoverageReport{reportPaths(t.States, states), reportPaths(t.Events, events), reportPaths(t.Actions, actions), []Gap{}}
	rules, err := expandRules(t.Properties)
	if err != nil {
		return CoverageReport{}, err
	}
	for i, p := range rules {
		if _, ok := events[p.Reset]; p.Reset != "" && !ok {
			r.Vacuous = append(r.Vacuous, Gap{i, "boundary", p.Reset})
		}
		if err := t.validateRule(p); err != nil {
			return CoverageReport{}, err
		}
		if _, ok := actions[p.Action]; !ok {
			r.Vacuous = append(r.Vacuous, Gap{i, "action", p.Action})
		}
		if _, ok := actions[p.Prior]; p.Prior != "" && !ok {
			r.Vacuous = append(r.Vacuous, Gap{i, "action", p.Prior})
		}
		if _, ok := events[p.Revoke]; p.Revoke != "" && !ok {
			r.Vacuous = append(r.Vacuous, Gap{i, "revoke", p.Revoke})
		}
		if _, ok := events[p.Event]; p.Event != "" && !ok {
			r.Vacuous = append(r.Vacuous, Gap{i, "event", p.Event})
		}
	}
	return r, nil
}
