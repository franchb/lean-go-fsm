package gotable

import (
	"bytes"
	"errors"
	"slices"
	"testing"
)

func TestControlProperties(t *testing.T) {
	type row = Row[string, string, string]
	tab := Table[string, string, string]{
		Name: "Control", Initial: "new", States: []string{"new", "pending", "done"},
		Events: []string{"begin", "finish", "audit", "reopen"}, Actions: []string{"record"},
		Rows: []row{
			{"new", "begin", "pending", nil},
			{"pending", "finish", "done", nil},
			{"done", "audit", "done", []string{"record"}},
		},
		Properties: []Property{ClosedSet("pending", "done"), Absorbing("done")},
	}
	certs, err := tab.Check()
	if err != nil || len(certs) != 2 {
		t.Fatal(certs, err)
	}
	// An edge within the closed set can still break absorption.
	tab.Rows = append(tab.Rows, row{"done", "reopen", "pending", nil})
	var v *Violation
	if _, err := tab.Check(); !errors.As(err, &v) || v.Rule.Kind != "absorbing" || len(v.Trace) != 3 ||
		v.Trace[2].Event != "reopen" || len(v.Trace[2].Actions) != 0 {
		t.Fatal("expected absorption violation", err)
	}
	tab.Rows = append(tab.Rows, row{"pending", "reopen", "new", nil})
	if _, err := tab.Check(); !errors.As(err, &v) || v.Rule.Kind != "closed-set" || len(v.Trace) != 2 ||
		v.Trace[0].Event != "begin" || v.Trace[1].Event != "reopen" {
		t.Fatal("expected shortest escape", err)
	}
}

func TestControlCoverage(t *testing.T) {
	tab := Table[string, string, string]{
		Name: "Coverage", Initial: "here", States: []string{"here", "lost"}, Events: []string{"go"},
		Rows:       []Row[string, string, string]{{"here", "go", "here", nil}, {"lost", "go", "here", nil}},
		Properties: []Property{ClosedSet("here", "lost"), Absorbing("lost")},
	}
	if _, err := tab.Check(); err != nil {
		t.Fatal("unreachable departure should not violate absorption", err)
	}
	report, err := tab.Coverage()
	if err != nil || !slices.Equal(report.Vacuous, []Gap{{0, "state", "lost"}, {1, "state", "lost"}}) {
		t.Fatal(report, err)
	}
	tab.StrictCoverage = true
	if _, err := tab.Check(); !errors.Is(err, ErrUncovered) {
		t.Fatal("strict coverage accepted unreachable state", err)
	}
}

func TestControlOperands(t *testing.T) {
	tab := Table[string, string, string]{Name: "Invalid", Initial: "s", States: []string{"s", "t"}, Events: []string{"e"}, Actions: []string{"a"}}
	for _, p := range []Property{
		ClosedSet[string](), ClosedSet("s", "s"), ClosedSet("s", "other"), Absorbing("other"),
		{Kind: "absorbing", States: []string{"s", "t"}},
		{Kind: "closed-set", States: []string{"s"}, Action: "a"},
		{Kind: "closed-set", States: []string{"s"}, Event: "e"},
		{Kind: "at-most-once", Action: "a", States: []string{"s"}},
		PerCycle("e", Absorbing("s")),
	} {
		tab.Properties = []Property{p}
		if _, err := tab.Check(); err == nil {
			t.Error("accepted malformed property", p)
		}
	}
}

func TestControlMonitor(t *testing.T) {
	tab := Table[string, string, string]{
		Name: "Monitor", Initial: "s", States: []string{"s", "t"}, Events: []string{"stay", "missing"},
		Rows:       []Row[string, string, string]{{"s", "stay", "s", nil}},
		Properties: []Property{Absorbing("s")},
	}
	var declaration bytes.Buffer
	if err := tab.Write(&declaration); err != nil {
		t.Fatal(err)
	}
	m, err := StartMonitor(declaration.String(), "s", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Observe(Observation{"stay", true, "t", nil}); !errors.Is(err, ErrProperty) {
		t.Fatal("accepted an observed departure", err)
	}
	if err := m.Replay([]Observation{{"missing", false, "s", nil}, {"stay", true, "s", nil}}); err != nil {
		t.Fatal(err)
	}
}
