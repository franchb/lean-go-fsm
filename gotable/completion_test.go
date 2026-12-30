package gotable

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

type automatic = Automatic[string, string]

func completionExample() exampleChart {
	return exampleChart{
		Name: "Approval", Initial: "open",
		Events:  []string{"submit", "done", "always"},
		Actions: []string{"begin", "receive", "validate", "close", "approve", "notify", "other"},
		Nodes: []Node[string, string]{
			{ID: "open", Entry: []string{"begin"}},
			{ID: "review", Initial: "waiting", Exit: []string{"close"}},
			{ID: "waiting", Parent: "review"},
			{ID: "checked", Parent: "review", Entry: []string{"validate"}},
			{ID: "approved"},
			{ID: "ready", Entry: []string{"notify"}},
		},
		Handlers: []Handler[string, string, string]{
			{Source: "waiting", Event: "submit", Target: "checked", Actions: []string{"receive"}},
		},
		Final: []string{"checked"},
		Done:  []automatic{{Source: "review", Target: "approved", Actions: []string{"approve"}}},
		Always: []automatic{
			{Source: "open", Target: "review"},
			{Source: "approved", Target: "ready"},
			// Parent completion wins over the leaf's eventless rule.
			{Source: "checked", Target: "waiting", Actions: []string{"other"}},
		},
	}
}

func TestCompletionSettlesAndRebuilds(t *testing.T) {
	c := completionExample()
	c.Limit = 2 // The transient configurations must not consume public slots.
	flat, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(flat.States, []string{"waiting", "ready"}) || flat.Initial != "waiting" ||
		!slices.Equal(flat.Startup, []string{"begin"}) || len(flat.Rows) != 1 {
		t.Fatal(flat)
	}
	m, err := flat.Compile()
	if err != nil {
		t.Fatal(err)
	}
	next, actions, ok := m.Step(flat.Initial, "submit")
	want := []string{"receive", "validate", "close", "approve", "notify"}
	if next != "ready" || !ok || !slices.Equal(actions, want) {
		t.Fatal(next, actions, ok)
	}
	for _, e := range c.Events {
		if s, actions, ok := m.Step(next, e); ok || s != next || len(actions) != 0 {
			t.Fatal("unexpected public rule", e, s, actions, ok)
		}
	}
	var doc bytes.Buffer
	wantRanks := slices.Clone(flat.Hierarchy.Ranks)
	flat.Hierarchy.Ranks = nil
	if err := flat.Write(&doc); err != nil {
		t.Fatal(err)
	}
	restored, err := Read(&doc)
	if err != nil || !slices.Equal(restored.Hierarchy.Ranks, wantRanks) ||
		!slices.Contains(wantRanks, AutomaticRank{"checked", 1, 2}) {
		t.Fatal(restored.Hierarchy, err)
	}
	restored.Hierarchy.Done[0].Actions = []string{"other"}
	doc.Reset()
	if err := restored.Write(&doc); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(&doc); err == nil || !strings.Contains(err.Error(), "disagree") {
		t.Fatal("accepted incorrect completion actions", err)
	}
}

func TestCompletionEntryAndPriority(t *testing.T) {
	c := completionExample()
	c.Initial = "checked"
	c.Done = []automatic{{Source: "review", Stay: true, Actions: []string{"approve"}}}
	c.Always = nil
	c.Handlers = []Handler[string, string, string]{
		{Source: "checked", Event: "done", Stay: true},
		{Source: "checked", Event: "always", Target: "checked"},
	}
	flat, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"validate", "approve"}
	if flat.Initial != "checked" || !slices.Equal(flat.Startup, want) ||
		len(flat.Rows) != 2 || len(flat.Rows[0].Actions) != 0 || !slices.Equal(flat.Rows[1].Actions, want) {
		t.Fatal(flat)
	}

	// An unhandled notification clears before leaf-first eventless lookup.
	// A grandparent with its own direct final child never receives this Done.
	c.Nodes = append(c.Nodes, Node[string, string]{ID: "outer", Initial: "review"}, Node[string, string]{ID: "otherFinal", Parent: "outer"})
	c.Nodes[1].Parent = "outer"
	c.Final = append(c.Final, "otherFinal")
	c.Done = []automatic{{Source: "outer", Target: "approved"}}
	c.Always = []automatic{
		{Source: "review", Target: "approved"},
		{Source: "checked", Target: "ready", Actions: []string{"other"}},
	}
	flat, err = c.Flatten()
	if err != nil || flat.Initial != "ready" || !slices.Equal(flat.Startup, []string{"validate", "close", "other", "notify"}) {
		t.Fatal(flat, err)
	}
}

func TestAutomaticHistoryAndInternal(t *testing.T) {
	c := example(Deep)
	c.Final = []string{"b"}
	c.Done = []automatic{{Source: "part", Target: "off"}}
	flat, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	// Leaving through completion remembers b. Restoring b raises Done again.
	if len(flat.Hierarchy.Configs) != 4 || !slices.Equal(flat.Hierarchy.Configs[1].Memory, []string{"b"}) {
		t.Fatal(flat.Hierarchy.Configs)
	}
	m, err := flat.Compile()
	if err != nil {
		t.Fatal(err)
	}
	off, actions, ok := m.Step(flat.Initial, "next")
	if !ok || !slices.Equal(actions, []string{"second", "exit"}) {
		t.Fatal(off, actions)
	}
	if s, actions, ok := m.Step(off, "back"); !ok || s != off || !slices.Equal(actions, []string{"start", "second", "exit"}) {
		t.Fatal(s, actions)
	}
	c.Done = []automatic{{Source: "part", Target: "a", Internal: true}}
	flat, err = c.Flatten()
	if err != nil || flat.Rows[0].Target != flat.Initial || !slices.Equal(flat.Rows[0].Actions, []string{"second", "first"}) {
		t.Fatal(flat, err)
	}
}

func TestAutomaticCycles(t *testing.T) {
	for _, tc := range []struct {
		rule automatic
		want string
	}{
		{automatic{Source: "ready", Target: "approved"}, "approved -> ready -> approved"},
		{automatic{Source: "ready", Stay: true}, "ready -> ready"},
		{automatic{Source: "ready", Target: "checked"}, "checked (pending) -> approved -> ready -> checked (pending)"},
	} {
		c := completionExample()
		c.Handlers = nil // The universal rank includes unreachable configurations.
		c.Always = append(c.Always, tc.rule)
		if _, err := c.Flatten(); err == nil || !strings.Contains(err.Error(), "automatic cycle: "+tc.want) {
			t.Fatalf("got %v, want %s", err, tc.want)
		}
	}
}

func TestInvalidAutomaticDeclarations(t *testing.T) {
	for _, change := range []func(*exampleChart){
		func(c *exampleChart) { c.Final = []string{"missing"} },
		func(c *exampleChart) { c.Final = []string{"checked", "checked"} },
		func(c *exampleChart) { c.Final = []string{"review"} },
		func(c *exampleChart) { c.Final = []string{"approved"} },
		func(c *exampleChart) { c.Done[0].Source = "checked" },
		func(c *exampleChart) { c.Done[0].Stay = true },
		func(c *exampleChart) { c.Done[0].Internal = true },
		func(c *exampleChart) { c.Done = append(c.Done, c.Done[0]) },
		func(c *exampleChart) { c.Always = append(c.Always, c.Always[0]) },
		func(c *exampleChart) { c.Always[0].Actions = []string{"missing"} },
		func(c *exampleChart) { c.Always[0].Source = "missing" },
		func(c *exampleChart) { c.Always[0].Target = "missing" },
		func(c *exampleChart) {
			c.Timers = []TimerSpec{{Owner: "waiting", Target: "ready", Arm: "arm", Cancel: "stop", Timeout: "done", Delay: 1}}
			c.Actions = append(c.Actions, "arm", "stop")
			c.Done[0].Actions = []string{"stop"}
		},
	} {
		c := completionExample()
		change(&c)
		if _, err := c.Flatten(); err == nil {
			t.Fatal("accepted invalid automatic declaration", c)
		}
	}
}
