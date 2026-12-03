package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func graphFixture() modelTable {
	return modelTable{
		Schema: tableSchema, Machine: "Demo", Initial: "Demo.State.Paused",
		States: []string{"Demo.State.Paused", "Demo.State.Ready"}, Events: []string{"Demo.Event.Resume", "Demo.Event.Hold"},
		Actions: []string{"Demo.Action.B", "Demo.Action.A"},
		Transitions: []transition{
			{Source: "Demo.State.Paused", Event: "Demo.Event.Resume", Target: "Demo.State.Ready", Actions: []string{"Demo.Action.B", "Demo.Action.A", "Demo.Action.B"}},
			{Source: "Demo.State.Paused", Event: "Demo.Event.Hold", Target: "Demo.State.Paused", Actions: []string{}},
		},
	}
}

func TestGraphIsStableAndPreservesActionOrder(t *testing.T) {
	table := graphFixture()
	first := string(renderDOT(table))
	slices.Reverse(table.States)
	slices.Reverse(table.Transitions)
	if got := string(renderDOT(table)); got != first {
		t.Fatalf("reordered input changed DOT:\n%s", got)
	}
	for _, line := range []string{
		`"__initial" -> "Demo.State.Paused";`,
		`"Demo.State.Paused" -> "Demo.State.Paused" [label="Hold"];`,
		`"Demo.State.Paused" -> "Demo.State.Ready" [label="Resume / B, A, B"];`,
	} {
		if !strings.Contains(first, line) {
			t.Errorf("missing %q in\n%s", line, first)
		}
	}
	if got := dotString(`a"b\N`); got != `"a\"b\\N"` {
		t.Errorf("quoted DOT = %s", got)
	}
}

func TestGraphRejectsInvalidTableBeforeWriting(t *testing.T) {
	for name, change := range map[string]func(*modelTable){
		"version":             func(m *modelTable) { m.Schema = "v2" },
		"initial":             func(m *modelTable) { m.Initial = "Demo.State.Unknown" },
		"duplicate state":     func(m *modelTable) { m.States = append(m.States, m.Initial) },
		"duplicate edge":      func(m *modelTable) { m.Transitions = append(m.Transitions, m.Transitions[0]) },
		"target":              func(m *modelTable) { m.Transitions[0].Target = "Demo.State.Unknown" },
		"event":               func(m *modelTable) { m.Transitions[0].Event = "Demo.Event.Unknown" },
		"action":              func(m *modelTable) { m.Transitions[0].Actions = []string{"Demo.Action.Unknown"} },
		"missing action list": func(m *modelTable) { m.Transitions[0].Actions = nil },
	} {
		t.Run(name, func(t *testing.T) {
			table := graphFixture()
			change(&table)
			data, err := json.Marshal(table)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "model.json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := writeGraph(&out, path); err == nil || out.Len() != 0 {
				t.Fatalf("invalid table returned %v with output %q", err, out.String())
			}
		})
	}
}
