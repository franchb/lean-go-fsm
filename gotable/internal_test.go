package gotable

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestInternalDescendantLifecycle(t *testing.T) {
	c := example(Deep)
	c.Nodes[1].History = Shallow
	c.Nodes[1].Entry = []string{"enterPart"}
	c.Nodes[1].Exit = []string{"exitPart"}
	c.Nodes[2].Exit = []string{"exitA"}
	c.Nodes[3].Exit = []string{"exitB"}
	c.Actions = append(c.Actions, "enterPart", "exitPart", "exitA", "exitB", "reset")
	c.Events = append(c.Events, "retry", "again", "external")
	c.Handlers = append(c.Handlers,
		Handler[string, string, string]{Source: "root", Event: "retry", Target: "part", Internal: true, Actions: []string{"reset"}},
		Handler[string, string, string]{Source: "root", Event: "again", Target: "a", Internal: true, Actions: []string{"reset"}},
		Handler[string, string, string]{Source: "root", Event: "external", Target: "a", Actions: []string{"reset"}},
	)
	flat, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := flat.Write(&buf); err != nil {
		t.Fatal(err)
	}
	table, err := Read(bytes.NewReader(buf.Bytes()))
	if err != nil {
		t.Fatal(err)
	}
	tampered := bytes.Replace(buf.Bytes(), []byte(`"internal":true`), []byte(`"internal":false`), 1)
	if _, err := Read(bytes.NewReader(tampered)); err == nil {
		t.Fatal("accepted internal rows for an external declaration")
	}

	ref, err := table.Compile()
	if err != nil {
		t.Fatal(err)
	}
	l := table.Hierarchy
	state, _ := ref.Start()
	step := func(event, leaf, rootHistory, partHistory string, want ...string) {
		t.Helper()
		next, actions, handled := ref.Step(state, event)
		if !handled || !slices.Equal(actions, want) {
			t.Fatalf("%s on %s: %v, want %v", state, event, actions, want)
		}
		cfg := l.Configs[slices.Index(table.States, next)]
		if cfg.Leaf != leaf || cfg.Memory[l.Slots["root"]] != rootHistory || cfg.Memory[l.Slots["part"]] != partHistory {
			t.Fatalf("%s on %s: %+v, want leaf %s, root %q, part %q", state, event, cfg, leaf, rootHistory, partHistory)
		}
		state = next
	}
	step("next", "b", "", "", "exitA", "second")
	// Direct entry follows part's initial child despite its just-saved history.
	step("retry", "a", "", "b", "exitB", "exitPart", "reset", "enterPart", "first")
	step("next", "b", "", "b", "exitA", "second")
	step("leave", "off", "b", "b", "exitB", "exitPart", "exit")
	step("back", "b", "b", "b", "start", "enterPart", "second")
	step("again", "a", "b", "b", "exitB", "exitPart", "reset", "enterPart", "first")
	// The next retry exits the shared descendants, even the current leaf.
	step("again", "a", "b", "a", "exitA", "exitPart", "reset", "enterPart", "first")
	step("external", "a", "a", "a", "exitA", "exitPart", "exit", "reset", "start", "enterPart", "first")
}

func TestInvalidInternalMoves(t *testing.T) {
	for _, h := range []Handler[string, string, string]{
		{Source: "root"},
		{Source: "root", Target: "missing"},
		{Source: "root", Target: "root"},
		{Source: "root", Target: "off"},
		{Source: "part", Target: "root"},
		{Source: "a", Target: "b"},
		{Source: "root", Target: "part", Stay: true},
		{Source: "root", Target: "part", Resume: true},
	} {
		c := example(Deep)
		c.Nodes[1].History = Deep
		h.Event, h.Internal = "retry", true
		c.Events = append(c.Events, h.Event)
		c.Handlers = append(c.Handlers, h)
		if _, err := c.Flatten(); err == nil || !strings.Contains(err.Error(), "internal handler") {
			t.Fatalf("handler %+v: %v", h, err)
		}
	}
}

func TestInternalCannotReplaceTimerHandler(t *testing.T) {
	c := example(Deep)
	c.Events = append(c.Events, "timeout")
	c.Actions = append(c.Actions, "arm", "cancel")
	c.Timers = []Timer[string, string, string]{
		{Owner: "root", Target: "a", Timeout: "timeout", Arm: "arm", Cancel: "cancel", Delay: 1},
	}
	table, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	table.Hierarchy.Handlers[len(c.Handlers)].Internal = true
	if err := table.Hierarchy.checkTimers(); err == nil {
		t.Fatal("accepted an internal timeout that retains its timer owner")
	}
}
