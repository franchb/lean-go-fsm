package gotable

import (
	"fmt"
	"slices"
	"strings"
)

// Transition records one accepted input and its complete action list.
type Transition = Row[string, string, string]

// Distance is a finite search label used by the generated minimality proof.
type Distance struct {
	Visit
	Depth int
}

// Violation is the shortest failing prefix for the first failing property,
// with ties broken by event declaration order. An empty trace fails at startup.
type Violation struct {
	Rule      Property     `json:"property"`
	Initial   string       `json:"initial"`
	Startup   []string     `json:"startup"`
	Trace     []Transition `json:"trace"`
	Distances []Distance   `json:"-"`
}

func (p Property) subject() string {
	if len(p.States) != 0 {
		return fmt.Sprintf("%q", p.States)
	}
	return fmt.Sprintf("%q", p.Action)
}

func (v *Violation) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s failed for %s", v.Rule.Kind, v.Rule.subject())
	if v.Rule.Event != "" {
		fmt.Fprintf(&b, " with event %q", v.Rule.Event)
	}
	if v.Rule.Prior != "" {
		fmt.Fprintf(&b, " after %q", v.Rule.Prior)
	}
	fmt.Fprintf(&b, ". Shortest trace starts at %s", v.Initial)
	if len(v.Trace) == 0 {
		fmt.Fprintf(&b, " (startup %q)", v.Startup)
	}
	for _, r := range v.Trace {
		fmt.Fprintf(&b, " --%s--> %s %q", r.Event, r.Target, r.Actions)
	}
	return b.String()
}

type predecessor struct {
	parent int
	via    Transition
	depth  int
}

func failure(p Property, start []string, visits []Visit, parents []predecessor, at int, last Transition) *Violation {
	trace := []Transition{last}
	for i := at; parents[i].parent >= 0; i = parents[i].parent {
		trace = append(trace, parents[i].via)
	}
	slices.Reverse(trace)
	v := &Violation{Rule: p, Initial: visits[0].State, Startup: start, Trace: trace}
	for i, visit := range visits {
		v.Distances = append(v.Distances, Distance{visit, parents[i].depth})
	}
	return v
}

// Replay checks the trace against a fresh handler. Supply its startup
// observation and return its post-state and ordered actions for each event.
func (v *Violation) Replay(initial string, startup []string, send func(string) (string, []string, bool, error)) error {
	if initial != v.Initial || !slices.Equal(startup, v.Startup) {
		return fmt.Errorf("startup differs from counterexample")
	}
	state := initial
	for i, row := range v.Trace {
		if send == nil || row.Source != state {
			return fmt.Errorf("counterexample step %d: missing handler or discontinuous source", i)
		}
		target, actions, ok, err := send(row.Event)
		if err != nil {
			return fmt.Errorf("counterexample step %d: %w", i, err)
		}
		if !ok || target != row.Target || !slices.Equal(actions, row.Actions) {
			return fmt.Errorf("counterexample step %d: %q from %q produced %q %q, accepted=%t", i, row.Event, state, target, actions, ok)
		}
		state = target
	}
	return nil
}
