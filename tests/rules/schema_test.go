package policy_test

import (
	"errors"
	"slices"
	"testing"

	p "example.org/policy"
	m "example.org/policy/revisedparts"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestNamedUpgrade(t *testing.T) {
	chart := p.Parts
	chart.Initial = p.Part{Kind: "waiting", Values: []p.PartNumber{1, 2}}
	chart.Configs = []p.Part{chart.Initial, p.Parts.Configs[1]}
	old, err := chart.Table()
	if err != nil {
		t.Fatal(err)
	}
	bad := chart
	bad.Fields = []string{"attempt", "part"}
	changed, err := bad.Table()
	if err != nil {
		t.Fatal(err)
	}
	var field *gotable.FieldChange
	if _, err = gotable.Upgrade(old, changed); !errors.As(err, &field) || field.Index != 0 || field.Before != "part" || field.After != "attempt" {
		t.Fatal(err)
	}
	alternate, err := chart.InFieldOrder("attempt", "part")
	if err != nil {
		t.Fatal(err)
	}
	normalized, err := alternate.InFieldOrder(old.Tuples.Fields...)
	if err != nil {
		t.Fatal(err)
	}
	candidate, err := normalized.Table()
	if err != nil {
		t.Fatal(err)
	}
	effective, err := gotable.Upgrade(old, candidate)
	if err != nil {
		t.Fatal(err)
	}
	machine, err := effective.Compile()
	if err != nil {
		t.Fatal(err)
	}
	_, actions, ok := machine.Step(old.Initial, "ackV1V2")
	if !ok || !slices.Equal(actions, []string{"commit"}) {
		t.Fatal(actions)
	}
	next, as := m.Step(m.StateWaitingV2V2(), m.EventRetryV1V1())
	if next != m.StateWaitingV1V1() || len(as) != 0 {
		t.Fatal(next, as)
	}
}
