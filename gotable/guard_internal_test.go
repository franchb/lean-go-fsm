package gotable

import (
	"slices"
	"strings"
	"testing"
)

func TestGuardedInternalHistory(t *testing.T) {
	base := example(Deep)
	base.Nodes[1].History = Shallow
	base.Nodes[1].Entry, base.Nodes[1].Exit = []string{"enterPart"}, []string{"exitPart"}
	base.Nodes[2].Exit, base.Nodes[3].Exit = []string{"exitA"}, []string{"exitB"}
	type rule = TupleRule[string, string, string, uint8]
	c := GuardedChart[string, string, string, uint8]{
		Name: "Retry", Initial: base.Initial, Nodes: base.Nodes,
		Actions: append(base.Actions, "enterPart", "exitPart", "exitA", "exitB", "record"),
		Fields:  []string{"attempt"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}, {2}, {3}},
		Inputs: []Tuple[string, uint8]{
			{"next", []uint8{0}}, {"leave", []uint8{0}}, {"back", []uint8{0}},
			{"retry", []uint8{1}}, {"retry", []uint8{2}}, {"retry", []uint8{3}},
		},
		Handlers: []GuardedHandler[string, string, string, uint8]{
			{TupleRule: rule{Source: "a", Event: "next", When: []Compare{Any}, Target: "b"}},
			{TupleRule: rule{Source: "root", Event: "leave", When: []Compare{Any}, Target: "off"}},
			{TupleRule: rule{Source: "off", Event: "back", When: []Compare{Any}, Target: "root"}, Resume: true},
			{TupleRule: rule{Source: "a", Event: "retry", When: []Compare{LessEqual}, Refuse: true}},
			{TupleRule: rule{Source: "root", Event: "retry", When: []Compare{Any}, Target: "part",
				Set: []Assignment[uint8]{{Op: StorePayload}}, Actions: []string{"record"}}, Internal: true},
		},
	}
	tab, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	doc := testDocument(t, tab)
	tampered := strings.Replace(doc, `"internal":true`, `"internal":false`, 1)
	if _, err := Read(strings.NewReader(tampered)); err == nil {
		t.Fatal("accepted internal rows for an external declaration")
	}
	tab, err = Read(strings.NewReader(doc))
	if err != nil {
		t.Fatal(err)
	}
	m, err := tab.Compile()
	if err != nil {
		t.Fatal(err)
	}
	s := tab.Initial
	layout := tab.Hierarchy
	step := func(event, leaf, root, part string, attempt uint64, actions ...string) {
		t.Helper()
		d := m.Decide(s, event)
		if !d.Handled || !slices.Equal(d.Actions, actions) {
			t.Fatalf("%s on %s: %+v, want %v", s, event, d, actions)
		}
		cfg := layout.Configs[slices.Index(tab.States, d.State)]
		if cfg.Leaf != leaf || cfg.Memory[layout.Slots["root"]] != root || cfg.Memory[layout.Slots["part"]] != part ||
			!slices.Equal(cfg.Data, []uint64{attempt}) {
			t.Fatalf("%s on %s: %+v", s, event, cfg)
		}
		s = d.State
	}
	step("nextV0", "b", "", "", 1, "exitA", "second")
	step("leaveV0", "off", "b", "b", 1, "exitB", "exitPart", "exit")
	step("backV0", "b", "b", "b", 1, "start", "enterPart", "second")
	// Retry enters the composite's initial child directly even with populated history.
	step("retryV2", "a", "b", "b", 2, "exitB", "exitPart", "record", "enterPart", "first")
	if d := m.Decide(s, "retryV1"); d.Handled || d.State != s || len(d.Actions) != 0 {
		t.Fatal("refusal must block the parent's update", d)
	}
	// Exiting the same child again updates only the descendant's history.
	step("retryV3", "a", "b", "a", 3, "exitA", "exitPart", "record", "enterPart", "first")
}

func TestGuardedInternalValidation(t *testing.T) {
	type handler = GuardedHandler[string, string, string, uint8]
	for name, mutate := range map[string]func(*handler){
		"missing":  func(h *handler) { h.Target = "" },
		"unknown":  func(h *handler) { h.Target = "other" },
		"self":     func(h *handler) { h.Target = "active" },
		"outside":  func(h *handler) { h.Target = "failed" },
		"ancestor": func(h *handler) { h.Source, h.Target = "attempt", "active" },
		"stay":     func(h *handler) { h.Stay = true },
		"resume":   func(h *handler) { h.Resume = true },
		"refuse":   func(h *handler) { h.Target, h.Refuse = "", true },
	} {
		t.Run(name, func(t *testing.T) {
			c := timedUpload()
			h := &c.Handlers[2]
			h.Source, h.Internal = "active", true
			mutate(h)
			if _, err := c.Flatten(); err == nil {
				t.Fatal("accepted invalid guarded internal move", h)
			}
		})
	}
	// An imported reserved timeout must remain external even for a proper descendant.
	c := timedUpload()
	c.Timers[1].Target = "attempt"
	tab, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	guards := tab.Hierarchy.Guards
	guards.Rules[len(guards.Rules)-1].Internal = true
	if err := tab.Hierarchy.checkTimers(); err == nil || !strings.Contains(err.Error(), "reserved timeout") {
		t.Fatal("accepted internal timeout", err)
	}
}
