package gotable

import (
	"bytes"
	"slices"
	"testing"
)

func TestGuardedChart(t *testing.T) {
	type rule = TupleRule[string, string, string, uint8]
	type handler = GuardedHandler[string, string, string, uint8]
	c := GuardedChart[string, string, string, uint8]{Name: "Choice", Initial: "p", Nodes: []Node[string, string]{{ID: "p", Initial: "x"}, {ID: "x", Parent: "p"}},
		Fields: []string{"balance"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}, {2}}, Inputs: []Tuple[string, uint8]{{"add", []uint8{1}}, {"add", []uint8{2}}},
		Actions: []string{"local", "parent"}, Handlers: []handler{
			{TupleRule: rule{Source: "x", Event: "add", When: []Compare{Greater}, Set: []Assignment[uint8]{{Op: StorePayload}}, Actions: []string{"local"}}, Stay: true},
			{TupleRule: rule{Source: "p", Event: "add", When: []Compare{Any}, Actions: []string{"parent"}}, Stay: true},
		}}
	tab, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	tab.Properties = []Property{ClosedSet(tab.States...)}
	tab.FixtureLimit = 2
	suite, err := tab.MonitorFixtures()
	if err != nil || len(suite.Cases) != 4 {
		t.Fatal(suite, err)
	}
	var b bytes.Buffer
	if err = tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	tab, err = Read(&b)
	if err != nil {
		t.Fatal(err)
	}
	m, err := tab.Compile()
	if err != nil {
		t.Fatal(err)
	}
	next, a, ok := m.Step(tab.Initial, "addV2")
	if !ok || !slices.Equal(a, []string{"local"}) || next == tab.Initial {
		t.Fatal(next, a)
	}
	if dst, a, ok := m.Step(next, "addV2"); !ok || dst != next || !slices.Equal(a, []string{"parent"}) {
		t.Fatal(dst, a)
	}
	tab.Hierarchy.Guards.Rules[0].When[0] = Less
	if err = tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	if _, err = Read(&b); err == nil {
		t.Fatal("altered guards accepted")
	}
	bad := c
	bad.Handlers = append(slices.Clone(c.Handlers), c.Handlers[0])
	if _, err = bad.Flatten(); err == nil {
		t.Fatal("overlap")
	}
	bad = c
	bad.Limit = 1
	if _, err = bad.Flatten(); err == nil {
		t.Fatal("truncated exploration")
	}
	bad = c
	bad.Handlers = slices.Clone(c.Handlers)
	bad.Handlers[0].Set = []Assignment[uint8]{{Op: SetValue, Value: 3}}
	if _, err = bad.Flatten(); err == nil {
		t.Fatal("out of domain")
	}
}
