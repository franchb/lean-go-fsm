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
	outcomes bool
	events   []string
	traces   [][]row
	table    map[key]row
}

// TestedCommands returns one for a v2 suite and two for v3 pairs.
// Check this when a test requires a particular coverage level.
func (s *Spec) TestedCommands() int { return s.commands }

type key struct{ state, event string }

type row struct {
	Source, Event, Target string
	Enabled               *bool
	Result                *string
	Actions               []string
}

// Parse accepts complete v2 or ordered-pair v3 fixtures. It checks the
// machine, initial state and declared event alphabet against the consumer's
// expectations. Include events that are refused everywhere.
// Use the original checked export: validation cannot authenticate a fixture.
func Parse(data []byte, machine, initial string, events ...string) (*Spec, error) {
	return parseFlat(data, machine, initial, events, false)
}

type flatFile struct {
	Schema, Machine, Initial string
	Cases                    [][]row
	TestedCommands           int
	Startup                  []string
}

func (f flatFile) commandCount(outcomes bool) (int, error) {
	if outcomes {
		if f.Schema != "lean-go-fsm/fixtures/v4" || (f.TestedCommands != 1 && f.TestedCommands != 2) || f.Startup == nil || slices.Contains(f.Startup, "") {
			return 0, fmt.Errorf("fsmtest: expected v4 outcomes with startup and one or two tested commands")
		}
		return f.TestedCommands, nil
	}
	switch f.Schema {
	case "lean-go-fsm/fixtures/v2":
		return 1, nil
	case "lean-go-fsm/fixtures/v3":
		return 2, nil
	default:
		return 0, fmt.Errorf("fsmtest: expected v2 or v3 fixtures")
	}
}

func parseFlat(data []byte, machine, initial string, events []string, outcomes bool) (*Spec, error) {
	var file flatFile
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("fsmtest: %w", err)
	}
	n, err := file.commandCount(outcomes)
	if err != nil {
		return nil, err
	}
	return file.validate(machine, initial, events, n, outcomes)
}

func (file flatFile) validate(machine, initial string, events []string, n int, outcomes bool) (*Spec, error) {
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

	s := &Spec{initial: initial, commands: n, outcomes: outcomes, events: slices.Clone(events), traces: file.Cases, table: make(map[key]row)}
	if outcomes {
		s.startup = file.Startup
	}
	if err := s.index(declared); err != nil {
		return nil, err
	}
	return s, nil
}

// Only the tested suffix can contain refusals. Setup must reach the
// declared source of the first tested command through handled events.
func (s *Spec) validatePath(trace []row, declared, states map[string]bool) error {
	if len(trace) < s.commands {
		return fmt.Errorf("expected at least %d steps", s.commands)
	}
	state := s.initial
	for j, r := range trace {
		if r.Source != state || r.Target == "" || !declared[r.Event] || r.Enabled == nil ||
			r.Actions == nil || slices.Contains(r.Actions, "") {
			return fmt.Errorf("invalid step %d at %s/%s", j+1, state, r.Event)
		}
		if s.outcomes && (r.Result == nil || *r.Enabled != (*r.Result != "")) {
			return fmt.Errorf("invalid result at %s/%s", state, r.Event)
		}
		if !*r.Enabled && (j < len(trace)-s.commands || state != r.Target || len(r.Actions) != 0) {
			return fmt.Errorf("invalid refusal at %s/%s", state, r.Event)
		}
		states[r.Target] = true
		state = r.Target
	}
	return nil
}

// A pair starts at the penultimate row's source, even if the first
// command is refused. The setup length does not affect the key.
type endpoint struct{ state, first, second string }

func (k endpoint) String() string {
	name := k.state + "/" + k.first
	if k.second != "" {
		return name + "/" + k.second
	}
	return name
}

func (s *Spec) endpoint(trace []row) endpoint {
	tested := trace[len(trace)-s.commands:]
	k := endpoint{state: tested[0].Source, first: tested[0].Event}
	if s.commands == 2 {
		k.second = tested[1].Event
	}
	return k
}

// Repeated observations of the same decision must agree across setup,
// both tested positions and all cases, regardless of case order.
func (s *Spec) record(r row) error {
	k := key{r.Source, r.Event}
	if prev, ok := s.table[k]; ok && (*prev.Enabled != *r.Enabled || prev.Target != r.Target ||
		!slices.Equal(prev.Actions, r.Actions) || (s.outcomes && *prev.Result != *r.Result)) {
		return fmt.Errorf("inconsistent step at %s/%s", r.Source, r.Event)
	}
	s.table[k] = r
	return nil
}

func (s *Spec) index(declared map[string]bool) error {
	states := map[string]bool{s.initial: true}
	seen := make(map[endpoint]bool, len(s.traces))
	for i, trace := range s.traces {
		if err := s.validatePath(trace, declared, states); err != nil {
			return fmt.Errorf("fsmtest: case %d: %w", i+1, err)
		}
		k := s.endpoint(trace)
		if seen[k] {
			return fmt.Errorf("fsmtest: duplicate endpoint %v", k)
		}
		seen[k] = true
		for _, r := range trace {
			if err := s.record(r); err != nil {
				return fmt.Errorf("fsmtest: case %d: %w", i+1, err)
			}
		}
	}
	seconds := []string{""}
	if s.commands == 2 {
		seconds = s.events
	}
	for state := range states {
		for _, first := range s.events {
			for _, second := range seconds {
				k := endpoint{state, first, second}
				if !seen[k] {
					return fmt.Errorf("fsmtest: missing endpoint %v", k)
				}
			}
		}
	}
	return nil
}
