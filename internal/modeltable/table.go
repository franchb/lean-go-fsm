package modeltable

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode"
)

const Schema = "lean-go-fsm/table/v1"

type Transition struct {
	Source  string   `json:"source"`
	Event   string   `json:"event"`
	Target  string   `json:"target"`
	Actions []string `json:"actions"`
}

type Table struct {
	Schema      string       `json:"schema"`
	Machine     string       `json:"machine"`
	Initial     string       `json:"initial"`
	States      []string     `json:"states"`
	Events      []string     `json:"events"`
	Actions     []string     `json:"actions"`
	Transitions []Transition `json:"transitions"`
}

func inventory(machine, kind string, names []string) (map[string]bool, error) {
	if names == nil {
		return nil, fmt.Errorf("missing %s inventory", kind)
	}
	prefix := machine + "." + kind + "."
	seen := make(map[string]bool, len(names))
	for _, name := range names {
		short, ok := strings.CutPrefix(name, prefix)
		if !ok || short == "" || strings.ContainsFunc(short, unicode.IsControl) {
			return nil, fmt.Errorf("invalid %s ID %q", kind, name)
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate %s ID %q", kind, name)
		}
		seen[name] = true
	}
	return seen, nil
}

func (t Table) Validate() error {
	if t.Schema != Schema {
		return fmt.Errorf("unsupported table schema %q", t.Schema)
	}
	if t.Machine == "" || strings.ContainsFunc(t.Machine, unicode.IsControl) {
		return fmt.Errorf("invalid model name %q", t.Machine)
	}
	states, err := inventory(t.Machine, "State", t.States)
	if err != nil {
		return err
	}
	events, err := inventory(t.Machine, "Event", t.Events)
	if err != nil {
		return err
	}
	actions, err := inventory(t.Machine, "Action", t.Actions)
	if err != nil {
		return err
	}
	if !states[t.Initial] {
		return fmt.Errorf("unknown initial state %q", t.Initial)
	}
	if t.Transitions == nil {
		return fmt.Errorf("missing transition rows")
	}
	seen := make(map[[2]string]bool, len(t.Transitions))
	for _, r := range t.Transitions {
		if !states[r.Source] || !events[r.Event] || !states[r.Target] {
			return fmt.Errorf("unknown state or event in row %q on %q to %q", r.Source, r.Event, r.Target)
		}
		key := [2]string{r.Source, r.Event}
		if seen[key] {
			return fmt.Errorf("duplicate transition for %q on %q", r.Source, r.Event)
		}
		seen[key] = true
		if r.Actions == nil {
			return fmt.Errorf("missing actions for %q on %q", r.Source, r.Event)
		}
		for _, action := range r.Actions {
			if !actions[action] {
				return fmt.Errorf("unknown action %q", action)
			}
		}
	}
	return nil
}

func Decode(data []byte) (Table, error) {
	var table Table
	err := json.Unmarshal(data, &table)
	if err == nil {
		err = table.Validate()
	}
	if err != nil {
		return Table{}, fmt.Errorf("invalid finite-control export: %w", err)
	}
	return table, nil
}
