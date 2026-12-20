// Package tlc replays a TLC JSON counterexample against a Go handler.
// Agreement on a mapped trace gives test evidence only for that trace.
package tlc

import (
	"encoding/json/jsontext"
	"fmt"
	"reflect"
)

// Step is a transition from state Source to state Target in TLC's original
// one-based numbering. Before and After are the corresponding JSON records.
// Context holds the action's variable bindings when TLC supplies them.
// Treat all three JSON values as read-only.
type Step struct {
	Source, Target int
	Action         string
	Module         string
	Line, Column   int
	Before, After  jsontext.Value
	Context        jsontext.Value
}

func (s Step) label() string {
	label := fmt.Sprintf("step %d (%s, state %d -> %d)", s.Source, s.Action, s.Source, s.Target)
	if s.Module != "" {
		label += fmt.Sprintf(" at %s:%d:%d", s.Module, s.Line, s.Column)
	}
	return label
}

// Rule must either map one action to a Go input and expected observation
// or explicitly ignore it. Map must be independent of the handler and return
// stable values. Errors reject the trace before the first input is sent.
type Rule[I, O any] struct {
	Map    func(Step) (input I, want O, err error)
	Ignore bool
}

type check[I, O any] struct {
	label string
	input I
	want  O
}

func project[I, O any](g graph, rules map[string]Rule[I, O]) ([]check[I, O], error) {
	var checks []check[I, O]
	for i := range g.Actions {
		s, err := g.step(i)
		if err != nil {
			return nil, fmt.Errorf("tlc: step %d: %w", i+1, err)
		}
		rule, ok := rules[s.Action]
		if !ok {
			return nil, fmt.Errorf("tlc: %s: unmapped action", s.label())
		}
		if rule.Ignore == (rule.Map != nil) {
			return nil, fmt.Errorf("tlc: %s: specify exactly one of Map or Ignore", s.label())
		}
		if rule.Ignore {
			continue
		}
		input, want, err := rule.Map(s)
		if err != nil {
			return nil, fmt.Errorf("tlc: %s: map: %w", s.label(), err)
		}
		checks = append(checks, check[I, O]{s.label(), input, want})
	}
	if len(checks) == 0 {
		return nil, fmt.Errorf("tlc: no mapped inputs")
	}
	return checks, nil
}

// Replay reads TLC's -dumpTrace json output. Each action name needs an exact
// rule. The trace must exercise at least one input. A final loop edge, if
// present, runs once. Supply a fresh handler in the model's initial state.
// Replay compares observations with reflect.DeepEqual and stops at the first
// handler error or difference, retaining the original step even after ignores.
func Replay[I, O any](data []byte, rules map[string]Rule[I, O], send func(I) (O, error)) error {
	if send == nil {
		return fmt.Errorf("tlc: missing handler")
	}
	g, err := parse(data)
	if err != nil {
		return err
	}
	checks, err := project(g, rules)
	if err != nil {
		return err
	}
	for _, c := range checks {
		got, err := send(c.input)
		if err != nil {
			return fmt.Errorf("tlc: %s: send: %w", c.label, err)
		}
		if !reflect.DeepEqual(got, c.want) {
			return fmt.Errorf("tlc: %s: got %+v, want %+v", c.label, got, c.want)
		}
	}
	return nil
}
