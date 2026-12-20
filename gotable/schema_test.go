package gotable

import (
	"errors"
	"slices"
	"testing"
)

func TestFieldOrder(t *testing.T) {
	type value = Tuple[string, uint16]
	chart := TupleChart[string, string, string, uint16]{Name: "Read", Fields: []string{"part", "attempt"}, Initial: value{"s", []uint16{1, 2}},
		Configs: []value{{"s", []uint16{1, 2}}}, Inputs: []value{{"ack", []uint16{1, 3}}},
		Rows: []TupleRule[string, string, string, uint16]{{Source: "s", Event: "ack", Target: "s", When: []Compare{Equal, Greater}, Set: []Assignment[uint16]{{Op: StorePayload}, {Op: SetValue, Value: 2}}}}}
	old, err := chart.Table()
	if err != nil {
		t.Fatal(err)
	}
	next := old
	next.Tuples = nil
	if _, err = Upgrade(old, next); !errors.Is(err, ErrIncompatible) {
		t.Fatal(err)
	}
	for _, fields := range [][]string{{"attempt", "part"}, {"part", "try"}} {
		changed := chart
		changed.Fields = fields
		next, err = changed.Table()
		if err != nil {
			t.Fatal(err)
		}
		var change *FieldChange
		if _, err = Upgrade(old, next); !errors.As(err, &change) || change.After != fields[change.Index] {
			t.Fatal(err)
		}
	}
	for _, fields := range [][]string{{"part"}, {"part", "part"}, {"part", "unknown"}} {
		if _, err := chart.InFieldOrder(fields...); err == nil {
			t.Fatal(fields)
		}
	}
	perm, err := chart.InFieldOrder("attempt", "part")
	if err != nil || !slices.Equal(perm.Initial.Values, []uint16{2, 1}) || perm.Rows[0].When[0] != Greater || perm.Rows[0].Set[0].Value != 2 {
		t.Fatal(perm, err)
	}
	if _, err = perm.Table(); err != nil {
		t.Fatal(err)
	}
	back, err := perm.InFieldOrder(chart.Fields...)
	if err != nil {
		t.Fatal(err)
	}
	next, err = back.Table()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Upgrade(old, next); err != nil {
		t.Fatal(err)
	}
}
