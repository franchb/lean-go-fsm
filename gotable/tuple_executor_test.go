package gotable

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

type captureChart = TupleChart[string, string, label, uint16]

func tupleExecutor() captureChart {
	type value = Tuple[string, uint16]
	return captureChart{
		Name: "Upload", Fields: []string{"part", "attempt"},
		Initial: value{"active", []uint16{1, 1}},
		Configs: []value{{"active", []uint16{1, 1}}},
		Inputs:  []value{{"queue", []uint16{1, 2}}},
		Actions: []label{"save", "send"},
		Rows: []TupleRule[string, string, label, uint16]{
			{Source: "active", Event: "queue", Target: "active", When: []Compare{Any, Any}, Actions: []label{"save", "send"}},
		},
		Bindings: []TupleBinding[label]{{"save", Transactional, CaptureBefore}, {"send", AfterCommit, CaptureInput}},
	}
}

func TestTupleExecutorRoundtrip(t *testing.T) {
	c := tupleExecutor()
	table, err := c.Table()
	if err != nil {
		t.Fatal(err)
	}
	c.Bindings[0].Source = CaptureAfter
	var out bytes.Buffer
	if err := table.Write(&out); err != nil {
		t.Fatal(err)
	}
	doc := out.String()
	got, err := Read(&out)
	if err != nil {
		t.Fatal(err)
	}
	if got.Executor == nil || !slices.Equal(got.Executor.Phases, []ActionPhase[string]{{"save", Transactional}, {"send", AfterCommit}}) ||
		!slices.Equal(got.Tuples.Bindings, []TupleBinding[string]{{"save", Transactional, CaptureBefore}, {"send", AfterCommit, CaptureInput}}) {
		t.Fatalf("lost bindings %s", doc)
	}
	for _, rewrite := range [][2]string{
		{`"source":"input"`, `"source":"unknown"`},
		{`"phase":"transactional"`, `"phase":"afterCommit"`},
	} {
		if _, err := Read(strings.NewReader(strings.Replace(doc, rewrite[0], rewrite[1], 1))); err == nil {
			t.Fatalf("accepted %v", rewrite)
		}
	}
	got.Executor = nil
	if _, err := got.Compile(); err == nil {
		t.Fatal("accepted stripped executor")
	}
	table.Tuples.Bindings = nil
	if _, err := table.Compile(); err == nil {
		t.Fatal("accepted stripped bindings")
	}
}

func TestTupleExecutorRejectsInvalidBindings(t *testing.T) {
	for name, edit := range map[string]func(*captureChart){
		"missing":        func(c *captureChart) { c.Bindings = c.Bindings[:1] },
		"duplicate":      func(c *captureChart) { c.Bindings[1].Action = "save" },
		"unknown action": func(c *captureChart) { c.Bindings[0].Action = "other" },
		"unknown source": func(c *captureChart) { c.Bindings[0].Source = "live" },
		"empty source":   func(c *captureChart) { c.Bindings[1].Source = "" },
		"unknown phase":  func(c *captureChart) { c.Bindings[1].Phase = "other" },
		"reordered":      func(c *captureChart) { slices.Reverse(c.Rows[0].Actions) },
		"reserved name":  func(c *captureChart) { c.Inputs[0].Kind = "stage"; c.Rows[0].Event = "stage" },
		"command name":   func(c *captureChart) { c.Inputs[0].Kind = "stageCommand"; c.Rows[0].Event = "stageCommand" },
	} {
		t.Run(name, func(t *testing.T) {
			c := tupleExecutor()
			edit(&c)
			var out bytes.Buffer
			if err := c.WriteNamed(&out, "api", "example.org/model"); err == nil || out.Len() != 0 {
				t.Fatalf("accepted invalid binding %q: %v", out.String(), err)
			}
		})
	}
}

func TestTupleExecutorUpgrade(t *testing.T) {
	c := tupleExecutor()
	old, err := c.Table()
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(c.Bindings)
	next, err := c.Table()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(old, next); err != nil {
		t.Fatal(err)
	}
	c.Bindings[0].Source = CaptureAfter
	changed, err := c.Table()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(old, changed); !errors.Is(err, ErrIncompatible) {
		t.Fatal("changed source", err)
	}
}

func TestNamedExecutorOptIn(t *testing.T) {
	for _, phase := range []Phase{"", Transactional, AfterCommit} {
		c := tupleExecutor()
		if phase == "" {
			c.Bindings = nil
		} else {
			for i := range c.Bindings {
				c.Bindings[i].Phase = phase
			}
		}
		var out bytes.Buffer
		if err := c.WriteNamed(&out, "api", "example.org/model"); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out.String(), "func Stage(") != (phase != "") ||
			strings.Contains(out.String(), "func StageCommand(") != (phase != "") {
			t.Fatalf("phase %q: %s", phase, out.String())
		}
	}
}
