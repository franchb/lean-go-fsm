package gotable

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

func TestTimerBinding(t *testing.T) {
	type timer = Timer[string, string, string]
	type handler = Handler[string, string, string]
	c := Chart[string, string, string]{Name: "Owner", Initial: "a", Nodes: []Node[string, string]{{ID: "a"}, {ID: "b"}},
		Actions: []string{"enter", "exit"}, Events: []string{"timeout", "restart"},
		Handlers: []handler{{Source: "a", Event: "restart", Target: "a"}},
		Timers:   []timer{{Owner: "a", Arm: "enter", Cancel: "exit", Timeout: "timeout", Target: "b", Delay: 10}}}
	tab, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Nodes[0].Entry) != 0 || !slices.Equal(tab.Startup, []string{"enter"}) {
		t.Fatal(c.Nodes, tab.Startup)
	}
	var buf bytes.Buffer
	if err = tab.Write(&buf); err != nil {
		t.Fatal(err)
	}
	read, err := Read(&buf)
	if err != nil || len(read.Hierarchy.Timers) != 1 {
		t.Fatal(err)
	}
	read.Hierarchy.Timers[0].Delay = 11
	if _, err = Upgrade(tab, read); !errors.Is(err, ErrIncompatible) {
		t.Fatal("changed delay", err)
	}
	for _, d := range []timer{{Owner: "missing"}, {Owner: "a", Arm: "enter", Cancel: "enter"}, c.Timers[0]} {
		bad := c
		bad.Timers = append(slices.Clone(c.Timers), d)
		if _, err = bad.Flatten(); err == nil {
			t.Fatal(d)
		}
	}
	c.Handlers[0].Actions = []string{"exit"}
	if _, err = c.Flatten(); err == nil {
		t.Fatal("reserved marker")
	}
}
