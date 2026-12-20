// Package fsmtest checks a Go handler against lean-go-fsm fixtures.
// It needs only the Go standard library and a checked fixture export.
package fsmtest

import (
	"encoding/json"
	"fmt"
	"slices"
)

// Spec is a validated, read-only set of traces and their decision table.
type Spec struct {
	initial  string
	startup  []string
	commands int
	events   []string
	traces   [][]row
	table    map[key]row
}

type key struct{ state, event string }

type row struct {
	Source, Event, Target string
	Enabled               *bool
	Result                *string
	Actions               []string
}

// Parse checks the machine, initial state and declared event alphabet against
// the consumer's expectations. Include events that are refused everywhere.
// Use the original checked export: validation cannot authenticate a fixture.
func Parse(data []byte, machine, initial string, events ...string) (*Spec, error) {
	return parseFlat(data, machine, initial, events, false)
}

func parseFlat(data []byte, machine, initial string, events []string, outcomes bool) (*Spec, error) {
	var file struct {
		Schema, Machine, Initial string
		Cases                    [][]row
		TestedCommands           int
		Startup                  []string
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("fsmtest: %w", err)
	}
	if outcomes {
		if file.Schema != "lean-go-fsm/fixtures/v4" || file.TestedCommands != 1 || file.Startup == nil || slices.Contains(file.Startup, "") {
			return nil, fmt.Errorf("fsmtest: expected v4 outcome cases with startup and one tested command")
		}
	} else if file.Schema != "lean-go-fsm/fixtures/v2" {
		return nil, fmt.Errorf("fsmtest: expected v2 fixtures")
	}
	if machine == "" || file.Machine != machine ||
		initial == "" || file.Initial != initial || len(events) == 0 || len(file.Cases) == 0 {
		return nil, fmt.Errorf("fsmtest: expected complete cases for %q starting at %q with declared events", machine, initial)
	}
	declared := make(map[string]bool)
	for _, event := range events {
		if event == "" || declared[event] {
			return nil, fmt.Errorf("fsmtest: empty or duplicate event %q", event)
		}
		declared[event] = true
	}

	s := &Spec{initial: initial, events: slices.Clone(events), traces: file.Cases, table: make(map[key]row)}
	if outcomes {
		s.startup = file.Startup
		s.commands = file.TestedCommands
	}
	if err := s.index(declared); err != nil {
		return nil, err
	}
	return s, nil
}

// Each nonempty path starts at the declared initial state. Only its last
// command can be refused. Accumulate states even if a target has no cases.
func (s *Spec) validatePath(trace []row, declared, states map[string]bool) error {
	if len(trace) == 0 {
		return fmt.Errorf("empty path")
	}
	state := s.initial
	for j, r := range trace {
		if r.Source != state || r.Target == "" || !declared[r.Event] || r.Enabled == nil ||
			r.Actions == nil || slices.Contains(r.Actions, "") {
			return fmt.Errorf("invalid step %d at %s/%s", j+1, state, r.Event)
		}
		if s.startup != nil && (r.Result == nil || *r.Enabled != (*r.Result != "")) {
			return fmt.Errorf("invalid result at %s/%s", state, r.Event)
		}
		if !*r.Enabled && (j != len(trace)-1 || state != r.Target || len(r.Actions) != 0) {
			return fmt.Errorf("invalid refusal at %s/%s", state, r.Event)
		}
		states[r.Target] = true
		state = r.Target
	}
	return nil
}

// Index endpoints before checking prefixes so cases may arrive in any order.
func (s *Spec) index(declared map[string]bool) error {
	states := map[string]bool{s.initial: true}
	for i, trace := range s.traces {
		if err := s.validatePath(trace, declared, states); err != nil {
			return fmt.Errorf("fsmtest: case %d: %w", i+1, err)
		}
		last := trace[len(trace)-1]
		k := key{last.Source, last.Event}
		if _, exists := s.table[k]; exists {
			return fmt.Errorf("fsmtest: duplicate endpoint %s/%s", k.state, k.event)
		}
		s.table[k] = last
	}
	for state := range states {
		for _, event := range s.events {
			if _, ok := s.table[key{state, event}]; !ok {
				return fmt.Errorf("fsmtest: missing endpoint %s/%s", state, event)
			}
		}
	}
	for _, trace := range s.traces {
		for _, r := range trace[:len(trace)-1] {
			end := s.table[key{r.Source, r.Event}]
			if *end.Enabled != *r.Enabled || end.Target != r.Target || !slices.Equal(end.Actions, r.Actions) || (s.startup != nil && *end.Result != *r.Result) {
				return fmt.Errorf("fsmtest: inconsistent setup at %s/%s", r.Source, r.Event)
			}
		}
	}
	return nil
}
