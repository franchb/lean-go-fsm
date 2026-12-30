package gotable

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

type projectionChart = GuardedChart[string, string, label, uint16]

func namedGuards() projectionChart {
	type rule = TupleRule[string, string, label, uint16]
	return projectionChart{
		Name: "Transfer", Initial: "active",
		Nodes:  []Node[string, label]{{ID: "active", Initial: "busy", History: Deep}, {ID: "busy", Parent: "active"}, {ID: "paused"}},
		Fields: []string{"part", "attempt"}, InitialData: []uint16{1, 2}, Domain: [][]uint16{{1, 2}},
		Inputs:  []Tuple[string, uint16]{{"pause", []uint16{2, 1}}, {"resume", []uint16{1, 2}}},
		Actions: []label{"save", "review"},
		Handlers: []GuardedHandler[string, string, label, uint16]{
			{TupleRule: rule{Source: "active", Event: "pause", When: []Compare{Any, Any}, Target: "paused", Actions: []label{"save", "review"}}},
			{TupleRule: rule{Source: "paused", Event: "resume", When: []Compare{Any, Any}, Target: "active"}, Resume: true},
		},
		Bindings: []GuardBinding[label]{
			{"save", Transactional, []GuardArgument{{"attempt", CaptureAfter, "attempt"}}},
			{"review", AfterCommit, []GuardArgument{{"active", CaptureBefore, "part"}, {"requested", CaptureInput, "part"}}},
		},
	}
}

func TestGuardProjections(t *testing.T) {
	c := namedGuards()
	var out bytes.Buffer
	if err := c.WriteNamed(&out, "payload", "example.org/machine"); err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"payloadReview() Arguments", "Active: c.before.Part, Requested: c.input.Part",
		"Attempt: c.after.Attempt", "model.StatePaused__h_", "Review(context.Context, Arguments) error"} {
		if !strings.Contains(out.String(), text) {
			t.Errorf("missing %q", text)
		}
	}
	tbl, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	c.Bindings[1].Arguments[0].Source = CaptureAfter
	out.Reset()
	if err := tbl.Write(&out); err != nil {
		t.Fatal(err)
	}
	doc := out.String()
	saved, err := Read(&out)
	if err != nil || !slices.Equal(saved.Hierarchy.Guards.Bindings[1].Arguments, namedGuards().Bindings[1].Arguments) {
		t.Fatal("bindings changed", err)
	}
	for _, edit := range [][2]string{
		{`"source":"input"`, `"source":"unknown"`},
		{`"field":"part"`, `"field":"unknown"`},
		{`"phase":"transactional"`, `"phase":"afterCommit"`},
	} {
		if _, err := Read(strings.NewReader(strings.Replace(doc, edit[0], edit[1], 1))); err == nil {
			t.Errorf("accepted %v", edit)
		}
	}
	next, err := c.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(saved, next); !errors.Is(err, ErrIncompatible) {
		t.Fatal("changed field capture", err)
	}
	saved.Executor = nil
	if _, err := saved.Compile(); err == nil {
		t.Fatal("accepted missing executor")
	}
}

func TestInvalidGuardBindings(t *testing.T) {
	for name, mutate := range map[string]func(*projectionChart){
		"ambiguous phases":   func(c *projectionChart) { c.Executor = &Executor[label]{} },
		"no arguments":       func(c *projectionChart) { c.Bindings[0].Arguments = nil },
		"duplicate name":     func(c *projectionChart) { c.Bindings[1].Arguments[1].Name = "active" },
		"ambiguous field":    func(c *projectionChart) { c.Bindings[1].Arguments[1].Name = "Active" },
		"invalid identifier": func(c *projectionChart) { c.Bindings[0].Arguments[0].Name = "not valid" },
		"unknown source":     func(c *projectionChart) { c.Bindings[0].Arguments[0].Source = "next" },
		"unknown field":      func(c *projectionChart) { c.Bindings[0].Arguments[0].Field = "next" },
		"unknown action":     func(c *projectionChart) { c.Bindings[0].Action = "absent" },
		"duplicate action":   func(c *projectionChart) { c.Bindings[0].Action = "review" },
		"missing action":     func(c *projectionChart) { c.Bindings = c.Bindings[:1] },
		"unbound":            func(c *projectionChart) { c.Bindings = nil },
		"reserved input":     func(c *projectionChart) { c.Inputs[0].Kind = "arguments"; c.Handlers[0].Event = "arguments" },
		"bad phase order":    func(c *projectionChart) { slices.Reverse(c.Handlers[0].Actions) },
	} {
		t.Run(name, func(t *testing.T) {
			c := namedGuards()
			mutate(&c)
			var out bytes.Buffer
			if err := c.WriteNamed(&out, "payload", "example.org/machine"); err == nil || out.Len() != 0 {
				t.Errorf("accepted %s", name)
			}
		})
	}
}
