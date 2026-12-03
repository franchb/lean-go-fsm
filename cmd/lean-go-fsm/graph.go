package main

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
)

func writeGraph(out io.Writer, path string) error {
	var table modelTable
	switch filepath.Ext(path) {
	case ".lean":
		var err error
		table, err = exportTable(path)
		if err != nil {
			return err
		}
	case ".json":
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &table); err != nil {
			return fmt.Errorf("read transition table: %w", err)
		}
	default:
		return fmt.Errorf("graph expects a .lean model or an exported .json table")
	}
	if err := table.validate(); err != nil {
		return err
	}
	_, err := out.Write(table.dot())
	return err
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

func (t modelTable) validate() error {
	if t.Schema != tableSchema {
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

// Quote DOT strings and keep Graphviz escape sequences such as \N literal.
var dotEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

func dotString(s string) string { return `"` + dotEscapes.Replace(s) + `"` }

func (t modelTable) dot() []byte {
	var b bytes.Buffer
	fmt.Fprintf(&b, "digraph %s {\n", dotString(t.Machine))
	fmt.Fprintf(&b, "  graph [rankdir=LR, label=%s, labelloc=t];\n", dotString(t.Machine+" — finite event kinds"))
	fmt.Fprintln(&b, "  node [shape=box];")
	fmt.Fprintln(&b, `  "__initial" [shape=point, label=""];`)
	fmt.Fprintf(&b, "  \"__initial\" -> %s;\n", dotString(t.Initial))

	states := slices.Clone(t.States)
	slices.Sort(states)
	for _, s := range states {
		fmt.Fprintf(&b, "  %s [label=%s];\n", dotString(s), dotString(strings.TrimPrefix(s, t.Machine+".State.")))
	}
	rows := slices.Clone(t.Transitions)
	slices.SortFunc(rows, func(a, b transition) int {
		return cmp.Or(strings.Compare(a.Source, b.Source), strings.Compare(a.Event, b.Event))
	})
	for _, r := range rows {
		label := strings.TrimPrefix(r.Event, t.Machine+".Event.")
		if len(r.Actions) > 0 {
			short := make([]string, len(r.Actions))
			for i, a := range r.Actions {
				short[i] = strings.TrimPrefix(a, t.Machine+".Action.")
			}
			label += " / " + strings.Join(short, ", ")
		}
		fmt.Fprintf(&b, "  %s -> %s [label=%s];\n", dotString(r.Source), dotString(r.Target), dotString(label))
	}
	fmt.Fprintln(&b, "}")
	return b.Bytes()
}
