package gotable

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
)

func outcomeExample() Table[label, label, label] {
	return Table[label, label, label]{
		Name: "Order", States: []label{"new", "declined", "old"}, Initial: "new", Events: []label{"reserve", "retry"},
		Rows:     []Row[label, label, label]{{"new", "reserve", "declined", nil}, {"declined", "retry", "declined", nil}, {"old", "retry", "old", nil}},
		Outcomes: []Outcome[label, label]{{"new", "reserve", "SoldOut"}, {"declined", "retry", "SoldOut"}, {"old", "retry", "NoReply"}},
	}
}

func TestOutcomeRoundtrip(t *testing.T) {
	spec := outcomeExample()
	m, err := spec.Compile()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := spec.Write(&b); err != nil {
		t.Fatal(err)
	}
	restored, err := Read(&b)
	if err != nil || restored.Outcomes[0] != (Outcome[string, string]{"new", "reserve", "SoldOut"}) {
		t.Fatal(restored, err)
	}
	spec.Outcomes[0].Result = "Changed"
	d := m.Decide("new", "reserve")
	if !d.Handled || d.Result != "SoldOut" || d.State != "declined" || len(d.Actions) != 0 {
		t.Fatal(d)
	}
	if refused := m.Decide("new", "retry"); refused.Handled || refused.State != "new" || refused.Result != "" || len(refused.Actions) != 0 {
		t.Fatal(refused)
	}
}

func TestInvalidOutcome(t *testing.T) {
	for name, edit := range map[string]func([]Outcome[label, label]) []Outcome[label, label]{
		"missing":   func(r []Outcome[label, label]) []Outcome[label, label] { return r[:1] },
		"duplicate": func(r []Outcome[label, label]) []Outcome[label, label] { return append(r, r[0]) },
		"invalid":   func(r []Outcome[label, label]) []Outcome[label, label] { r[0].Result = ""; return r },
		"unhandled": func(r []Outcome[label, label]) []Outcome[label, label] { r[0].Event = "retry"; return r },
		"empty":     func(r []Outcome[label, label]) []Outcome[label, label] { return r[:0] },
	} {
		t.Run(name, func(t *testing.T) {
			spec := outcomeExample()
			spec.Outcomes = edit(spec.Outcomes)
			if _, err := spec.Compile(); err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("error = %v", err)
			}
		})
	}
}

func TestOutcomeUpgrade(t *testing.T) {
	spec := outcomeExample()
	old := spec
	old.Outcomes = nil
	if _, err := Upgrade(old, spec); err != nil {
		t.Fatal(err)
	}
	if _, err := Upgrade(spec, old); !errors.Is(err, ErrIncompatible) {
		t.Fatal(err)
	}
	for i := range spec.Outcomes {
		candidate := spec
		candidate.Outcomes = slices.Clone(spec.Outcomes)
		candidate.Outcomes[i].Result = "Reserved"
		if _, err := Upgrade(spec, candidate); !errors.Is(err, ErrIncompatible) {
			t.Fatal(i, err)
		}
	}
}
