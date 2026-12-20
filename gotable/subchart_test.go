package gotable

import (
	"bytes"
	"slices"
	"testing"
)

func TestPersistCallSiteAndHistory(t *testing.T) {
	type binding = Call[string, string, string, string, string]
	type route = Return[string, string]
	type node = Node[string, string]
	type handler = Handler[string, string, string]
	shared := Subchart[string, string, string, string, string]{
		Name: "Session", States: []string{"ready", "finished"}, Initial: "ready",
		Child: Chart[string, string, string]{Initial: "active",
			Events: []string{"enter", "advance", "pause", "resume", "ok", "ping"}, Actions: []string{"return"},
			Nodes:    []node{{ID: "active", Initial: "start", History: Deep}, {ID: "start", Parent: "active"}, {ID: "end", Parent: "active"}, {ID: "sleep"}, {ID: "passed"}},
			Handlers: []handler{{Source: "start", Event: "advance", Target: "end"}, {Source: "active", Event: "pause", Target: "sleep"}, {Source: "sleep", Event: "resume", Target: "active", Resume: true}, {Source: "end", Event: "ok", Target: "passed"}, {Source: "end", Event: "ping", Stay: true}}},
		Entries: map[string]string{"fresh": "start"}, Exits: map[string]string{"passed": "success"},
		Calls: []binding{{Site: "setup", Source: "ready", Event: "enter", Entry: "fresh", Returns: map[string]route{"success": {Target: "finished", Actions: []string{"return"}}}}},
	}
	tab, err := shared.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err = tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	rt, err := Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	m, err := rt.Compile()
	if err != nil {
		t.Fatal(err)
	}
	s := tab.Initial
	for _, e := range []string{"enter", "advance", "pause", "resume", "ping"} {
		dst, _, ok := m.Step(s, e)
		if !ok || e == "ping" && s != dst {
			t.Fatal(s, e, dst)
		}
		s = dst
	}
	if dst, actions, ok := m.Step(s, "ok"); !ok || dst != "finished" || !slices.Equal(actions, []string{"return"}) {
		t.Fatal(dst, actions)
	}
	rt.Calls.Calls[0].Returns["success"] = route{Target: "ready"}
	if _, err = rt.Compile(); err == nil {
		t.Fatal("edited binding")
	}
	invalid := shared
	invalid.Limit = 1
	if _, err = invalid.Flatten(); err == nil {
		t.Fatal("silently truncated")
	}
	invalid = shared
	invalid.Entries = map[string]string{"fresh": "passed"}
	if _, err = invalid.Flatten(); err == nil {
		t.Fatal("terminal entry")
	}
	invalid = shared
	invalid.Calls = append(slices.Clone(shared.Calls), shared.Calls[0])
	if _, err = invalid.Flatten(); err == nil {
		t.Fatal("duplicate call site")
	}
}
