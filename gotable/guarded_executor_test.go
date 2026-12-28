package gotable

import (
	"bytes"
	"slices"
	"strings"
	"testing"
)

func TestGuardedExecutor(t *testing.T) {
	type action string
	type rule = TupleRule[string, string, action, uint8]
	c := GuardedChart[string, string, action, uint8]{
		Name: "Dispatch", Initial: "parent",
		Fields: []string{"attempt"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}, {2}},
		Inputs: []Tuple[string, uint8]{{"send", []uint8{2}}, {"ack", []uint8{1}}, {"ack", []uint8{2}}},
		Nodes: []Node[string, action]{
			{ID: "parent", Initial: "idle"}, {ID: "idle", Parent: "parent"},
			{ID: "busy", Parent: "parent", Entry: []action{"notify"}},
		},
		Actions: []action{"save", "notify"},
		Handlers: []GuardedHandler[string, string, action, uint8]{
			{TupleRule: rule{Source: "idle", Event: "send", When: []Compare{Any}, Target: "busy",
				Set: []Assignment[uint8]{{Op: StorePayload}}, Actions: []action{"save"}}},
			{TupleRule: rule{Source: "busy", Event: "ack", When: []Compare{Different}, Refuse: true}},
			{TupleRule: rule{Source: "parent", Event: "ack", When: []Compare{Any}, Actions: []action{"save", "notify"}}, Stay: true},
		},
		Executor: &Executor[action]{Phases: []ActionPhase[action]{{"save", Transactional}, {"notify", AfterCommit}}},
	}
	table, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	c.Executor.Phases[0].Phase, c.Executor.Phases[1].Phase = AfterCommit, Transactional
	if _, err := c.Flatten(); err == nil || !strings.Contains(err.Error(), `chart path ["sendV2"]`) ||
		!strings.Contains(err.Error(), `["save" "notify"]`) {
		t.Fatal(err)
	}
	// The earlier table owns its phases. Import must preserve them while
	// recomputing all guarded decisions from the hierarchy.
	var buf bytes.Buffer
	if err := table.Write(&buf); err != nil {
		t.Fatal(err)
	}
	got, err := Read(&buf)
	if err != nil || got.Executor == nil || !slices.Equal(got.Executor.Phases, []ActionPhase[string]{{"save", Transactional}, {"notify", AfterCommit}}) {
		t.Fatal(got.Executor, err)
	}
	m, err := got.Compile()
	if err != nil {
		t.Fatal(err)
	}
	s, actions, ok := m.Step(got.Initial, "sendV2")
	if !ok || s != "busyV2" || !slices.Equal(actions, []string{"save", "notify"}) {
		t.Fatal(s, actions, ok)
	}
	if next, calls, ok := m.Step(s, "ackV1"); ok || next != s || len(calls) != 0 {
		t.Fatal(next, calls, ok)
	}
	if next, calls, ok := m.Step(s, "ackV2"); !ok || next != s || !slices.Equal(calls, actions) {
		t.Fatal(next, calls, ok)
	}
	got.Executor.Phases = got.Executor.Phases[:1]
	if err := got.Write(&buf); err == nil || !strings.Contains(err.Error(), "missing phase") || buf.Len() != 0 {
		t.Fatal(err)
	}
}
