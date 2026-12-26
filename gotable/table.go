// Package gotable declares finite, deterministic machines in Go. A compiled
// table is an independent reference interpreter for its generated package.
package gotable

import (
	"fmt"
	"regexp"
	"slices"
	"unicode"
	"unicode/utf8"
)

type Row[S, E, A ~string] struct {
	Source  S   `json:"source"`
	Event   E   `json:"event"`
	Target  S   `json:"target"`
	Actions []A `json:"actions"`
}

// Table lists the complete alphabet, including events refused in every
// state. Startup and row actions are ordered and may contain repetitions.
type Table[S, E, A ~string] struct {
	Name           string         `json:"name"`
	States         []S            `json:"states"`
	Events         []E            `json:"events"`
	Actions        []A            `json:"actions"`
	Initial        S              `json:"initial"`
	Startup        []A            `json:"startup"`
	Rows           []Row[S, E, A] `json:"rows"`
	Progress       []ProgressRule `json:"progress,omitempty"`
	Calls          *CallSpec      `json:"calls,omitempty"`
	Tuples         *TupleSpec     `json:"tuples,omitempty"`
	Data           *DataSpec      `json:"data,omitempty"`
	Requests       *RequestSpec   `json:"requests,omitempty"`
	Parallel       *ParallelSpec  `json:"parallel,omitempty"`
	Hierarchy      *Layout        `json:"hierarchy,omitempty"`
	InferenceLimit int            `json:"inferenceLimit,omitempty"`
	FixtureLimit   int            `json:"fixtureLimit,omitempty"`
	StrictCoverage bool           `json:"strictCoverage,omitempty"`
	Properties     []Property     `json:"properties,omitempty"`

	// Executor opts in to dispatch across an application-owned commit.
	Executor *Executor[A] `json:"executor,omitempty"`

	// Outcomes opts in to one business reply per handled pair.
	Outcomes []Outcome[S, E] `json:"outcomes,omitempty"`
}

type key[S, E ~string] struct {
	state S
	event E
}

// Machine owns copies of all actions and can be used concurrently.
type Machine[S, E, A ~string] struct {
	initial  S
	startup  []A
	rows     map[key[S, E]]Row[S, E, A]
	outcomes map[key[S, E]]string
}

var validName = regexp.MustCompile("^[A-Za-z][A-Za-z0-9_]*$")

func validLabel(v string) bool {
	return v != "" && utf8.ValidString(v) && !slices.ContainsFunc([]rune(v), unicode.IsControl)
}

func inventory[T ~string](what string, labels []T) (map[T]bool, error) {
	seen := make(map[T]bool, len(labels))
	for _, v := range labels {
		if !validLabel(string(v)) {
			return nil, fmt.Errorf("invalid %s label %q", what, v)
		}
		if seen[v] {
			return nil, fmt.Errorf("duplicate %s %q", what, v)
		}
		seen[v] = true
	}
	return seen, nil
}

func checkActions[A ~string](known map[A]bool, actions []A) error {
	for _, a := range actions {
		if !known[a] {
			return fmt.Errorf("unknown action %q", a)
		}
	}
	return nil
}

// Compile rejects undeclared labels and repeated state/event pairs before
// the reference interpreter or generation can use the table.
func (t Table[S, E, A]) Compile() (*Machine[S, E, A], error) {
	if t.InferenceLimit < 0 {
		return nil, fmt.Errorf("negative inference limit")
	}
	if err := t.checkDeclaration(); err != nil {
		return nil, err
	}
	return t.compileFlat()
}

func (t Table[S, E, A]) compileFlat() (*Machine[S, E, A], error) {
	if !validName.MatchString(t.Name) {
		return nil, fmt.Errorf("invalid machine name %q", t.Name)
	}
	states, err := inventory("state", t.States)
	if err != nil {
		return nil, err
	}
	if !states[t.Initial] {
		return nil, fmt.Errorf("unknown initial state %q", t.Initial)
	}
	events, err := inventory("event", t.Events)
	if err != nil {
		return nil, err
	}
	if len(events) == 0 {
		return nil, fmt.Errorf("empty event alphabet")
	}
	actions, err := inventory("action", t.Actions)
	if err != nil {
		return nil, err
	}
	if err := checkActions(actions, t.Startup); err != nil {
		return nil, err
	}
	return t.compileRows(states, events, actions)
}

func (t Table[S, E, A]) compileRows(states map[S]bool, events map[E]bool, actions map[A]bool) (*Machine[S, E, A], error) {
	m := &Machine[S, E, A]{initial: t.Initial, startup: slices.Clone(t.Startup), rows: make(map[key[S, E]]Row[S, E, A], len(t.Rows))}
	for i, row := range t.Rows {
		if !states[row.Source] || !states[row.Target] || !events[row.Event] {
			return nil, fmt.Errorf("row %d contains an unknown state or event", i)
		}
		if err := checkActions(actions, row.Actions); err != nil {
			return nil, fmt.Errorf("row %d: %w", i, err)
		}
		k := key[S, E]{row.Source, row.Event}
		if _, dup := m.rows[k]; dup {
			return nil, fmt.Errorf("duplicate transition for %q on %q", row.Source, row.Event)
		}
		row.Actions = slices.Clone(row.Actions)
		m.rows[k] = row
	}
	if err := t.checkExecutor(actions); err != nil {
		return nil, err
	}
	if err := m.indexOutcomes(t.Outcomes, t.Rows); err != nil {
		return nil, err
	}
	return m, nil
}

// Start returns the initial state and actions for a new instance.
func (m *Machine[S, E, A]) Start() (S, []A) { return m.initial, slices.Clone(m.startup) }

// Step reports false and stays put on missing rows. An explicit silent
// self-loop reports true.
func (m *Machine[S, E, A]) Step(s S, e E) (S, []A, bool) {
	row, found := m.rows[key[S, E]{s, e}]
	if !found {
		return s, nil, false
	}
	return row.Target, slices.Clone(row.Actions), true
}
