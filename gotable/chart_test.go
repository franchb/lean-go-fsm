package gotable

import (
	"bytes"
	"slices"
	"testing"
)

type exampleChart = Chart[string, string, string]

func example(mode History) exampleChart {
	return exampleChart{Name: "Flow", Initial: "root", Events: []string{"next", "leave", "back"}, Actions: []string{"start", "first", "second", "exit"},
		Nodes: []Node[string, string]{
			{ID: "root", Initial: "part", History: mode, Entry: []string{"start"}, Exit: []string{"exit"}},
			{ID: "part", Parent: "root", Initial: "a"},
			{ID: "a", Parent: "part", Entry: []string{"first"}},
			{ID: "b", Parent: "part", Entry: []string{"second"}},
			{ID: "off"},
		},
		Handlers: []Handler[string, string, string]{
			{Source: "a", Event: "next", Target: "b"},
			{Source: "root", Event: "leave", Target: "off"},
			{Source: "off", Event: "back", Target: "root", Resume: true},
		}}
}
func TestHistoryModes(t *testing.T) {
	for _, tc := range []struct {
		mode     History
		restored string
	}{{Shallow, "first"}, {Deep, "second"}} {
		c := example(tc.mode)
		flat, err := c.Flatten()
		if err != nil {
			t.Fatal(err)
		}
		ref, err := flat.Compile()
		if err != nil {
			t.Fatal(err)
		}
		s, start := ref.Start()
		if !slices.Equal(start, []string{"start", "first"}) {
			t.Fatal(start)
		}
		s, _, _ = ref.Step(s, "next")
		s, exit, ok := ref.Step(s, "leave")
		if !ok || !slices.Equal(exit, []string{"exit"}) {
			t.Fatal(exit)
		}
		_, entry, ok := ref.Step(s, "back")
		if !ok || !slices.Equal(entry, []string{"start", tc.restored}) {
			t.Fatal(entry)
		}
		var out bytes.Buffer
		if err := flat.Write(&out); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(bytes.NewReader(out.Bytes())); err != nil {
			t.Fatal(err)
		}
		flat.Rows[0].Target = flat.Initial
		out.Reset()
		if err := flat.Write(&out); err != nil {
			t.Fatal(err)
		}
		if _, err := Read(&out); err == nil {
			t.Fatal("import accepted altered flattened row")
		}
	}
}
func TestMalformedCharts(t *testing.T) {
	for _, change := range []func(*exampleChart){
		func(c *exampleChart) { c.Nodes[0].Parent = "a" },
		func(c *exampleChart) { c.Nodes[0].Initial = "a" },
		func(c *exampleChart) { c.Nodes[1].Parent = "missing" },
		func(c *exampleChart) { c.Nodes[3].History = Deep },
		func(c *exampleChart) { c.Handlers[0].Resume = true },
		func(c *exampleChart) { c.Handlers = append(c.Handlers, c.Handlers[0]) },
		func(c *exampleChart) { c.Limit = 1 },
	} {
		c := example(Deep)
		change(&c)
		if _, err := c.Flatten(); err == nil {
			t.Fatal("accepted malformed hierarchy", c)
		}
	}
}
