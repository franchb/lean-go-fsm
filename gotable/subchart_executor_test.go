package gotable

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

type sessionChart = Subchart[string, string, string, string, string]

func executorSession() sessionChart {
	type route = Return[string, string]
	return sessionChart{
		Name: "Session", Initial: "ready", States: []string{"ready", "retry", "done"},
		Child: Chart[string, string, string]{
			Initial: "open", Events: []string{"setup", "connect", "accept", "cancel", "restart"},
			Actions: []string{"save", "send"},
			Nodes: []Node[string, string]{
				{ID: "open", Entry: []string{"save"}, Exit: []string{"save"}},
				{ID: "pass", Exit: []string{"save"}},
			},
			Handlers: []Handler[string, string, string]{{Source: "open", Event: "accept", Target: "pass"}},
		},
		Entries: map[string]string{"fresh": "open"}, Exits: map[string]string{"pass": "ok"},
		Rows: []Row[string, string, string]{{Source: "done", Event: "restart", Target: "ready"}},
		// The second call returns to the first call's source.
		Calls: []siteBinding{
			{Site: "reconnect", Source: "retry", Event: "connect", Entry: "fresh", OwnerExit: []string{"save"},
				Returns:  map[string]route{"ok": {Target: "done", Actions: []string{"send"}}},
				Fallback: map[string]route{"cancel": {Target: "ready", Actions: []string{"send"}}}},
			{Site: "setup", Source: "ready", Event: "setup", Entry: "fresh", OwnerEntry: []string{"save"},
				Returns: map[string]route{"ok": {Target: "retry"}}},
		},
		Executor: &Executor[string]{Phases: []ActionPhase[string]{{"save", Transactional}, {"send", AfterCommit}}},
	}
}

func TestSubchartExecutorPhaseOrder(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*sessionChart)
		path   string
	}{
		{"parent row", func(c *sessionChart) { c.Rows[0].Actions = []string{"send", "save"} }, `"restart"]`},
		{"call to owner", func(c *sessionChart) { c.Calls[1].Actions = []string{"send"} }, `["setup"]`},
		{"owner to child", func(c *sessionChart) { c.Calls[0].OwnerEntry = []string{"send"} }, `["setup" "accept" "connect"]`},
		{"handler to exit", func(c *sessionChart) { c.Child.Handlers[0].Actions = []string{"send"} }, `"accept"]`},
		{"exit to owner", func(c *sessionChart) { c.Child.Nodes[1].Exit = []string{"send"} }, `["setup" "accept" "connect" "accept"]`},
		{"owner to return", func(c *sessionChart) {
			c.Calls[0].OwnerExit = []string{"send"}
			c.Calls[0].Returns["ok"] = Return[string, string]{Target: "done", Actions: []string{"save"}}
		}, `["setup" "accept" "connect" "accept"]`},
		{"owner to cancellation", func(c *sessionChart) {
			c.Calls[0].OwnerExit = []string{"send"}
			c.Calls[0].Fallback["cancel"] = Return[string, string]{Target: "ready", Actions: []string{"save"}}
		}, `["setup" "accept" "connect" "cancel"]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := executorSession()
			tc.change(&c)
			if _, err := c.Flatten(); err == nil || !strings.Contains(err.Error(), tc.path) || !strings.Contains(err.Error(), `follows afterCommit action "send"`) {
				t.Fatalf("expected phase error on path %s, got %v", tc.path, err)
			}
		})
	}
}

func TestSubchartExecutorImport(t *testing.T) {
	c := executorSession()
	tab, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	c.Executor.Phases[0].Phase = AfterCommit
	var b bytes.Buffer
	if err := tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	doc := b.Bytes()
	got, err := Read(bytes.NewReader(doc))
	if err != nil || got.Executor == nil || !slices.Equal(got.Executor.Phases, executorSession().Executor.Phases) {
		t.Fatal(got.Executor, err)
	}
	// Swap both phases in the wire document. The declarations still
	// match the rows, but a return would now write after sending.
	swapped := strings.NewReplacer("transactional", "afterCommit", "afterCommit", "transactional").Replace(string(doc))
	if _, err = Read(strings.NewReader(swapped)); err == nil || !strings.Contains(err.Error(), "follows afterCommit") {
		t.Fatal(err)
	}
	got.Rows[0].Actions = []string{"save"}
	if _, err = got.Compile(); err == nil {
		t.Fatal("accepted rows different from the composed declaration")
	}
	c = executorSession()
	c.Child.Executor = c.Executor
	if _, err = c.Flatten(); err == nil || !strings.Contains(err.Error(), "child executor") {
		t.Fatal(err)
	}
}
