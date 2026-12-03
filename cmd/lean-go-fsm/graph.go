package main

import (
	"bytes"
	"cmp"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
)

func writeGraph(out io.Writer, path string) error {
	var table modelTable
	var err error
	switch filepath.Ext(path) {
	case ".lean":
		table, err = exportTable(path)
		if err == nil {
			err = table.Validate()
		}
	case ".json":
		table, err = readTable(path)
	default:
		return fmt.Errorf("graph expects a .lean model or an exported .json table")
	}
	if err != nil {
		return err
	}
	_, err = out.Write(renderDOT(table))
	return err
}

// Quote DOT strings and keep Graphviz escape sequences such as \N literal.
var dotEscapes = strings.NewReplacer(`\`, `\\`, `"`, `\"`)

func dotString(s string) string { return `"` + dotEscapes.Replace(s) + `"` }

func renderDOT(t modelTable) []byte {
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
