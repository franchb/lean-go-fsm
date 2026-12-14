package replay

import (
	"encoding/json"
	"testing"
)

func typedCounter(t *testing.T, inputs []int, limit int) (TypedTable, error) {
	t.Helper()
	return ExploreTyped(0, inputs, limit, func(i int) (string, int) { return "count", i },
		func(i, x int) (int, bool, string, []uint64, error) { return (i + x) % 3, true, "", []uint64{1, 2}, nil })
}

func TestFiniteDiff(t *testing.T) {
	a, err := typedCounter(t, []int{0, 1}, 3)
	if err != nil {
		t.Fatal(err)
	}
	other := func() TypedTable {
		b, err := typedCounter(t, []int{1, 0}, 3)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if d, err := DiffTyped(a, other()); err != nil || d.Found {
		t.Fatal(d, err)
	}
	if _, err := typedCounter(t, []int{1}, 2); err == nil {
		t.Fatal("truncated domain")
	}
	if _, err := typedCounter(t, []int{1, 1}, 4); err == nil {
		t.Fatal("repeated input")
	}
	for _, breakIt := range []func(*TypedTable){
		func(b *TypedTable) { b.States[0].Steps = nil },
		func(b *TypedTable) { b.Inputs[0] = json.RawMessage("3") },
		func(b *TypedTable) { b.States[0].Steps[0].Enabled = nil },
		func(b *TypedTable) { b.States[0].Steps[0].Target = "missing" },
		func(b *TypedTable) { b.States[0].Steps[0].Reason = nil },
		func(b *TypedTable) { b.States[0].Steps[0].Effects = nil },
		func(b *TypedTable) { b.States[0].Data = nil },
	} {
		b := other()
		breakIt(&b)
		if _, err := DiffTyped(a, b); err == nil {
			t.Fatal("accepted invalid table", b)
		}
	}
	b := other()
	b.States[0].Data = json.RawMessage("5")
	if d, err := DiffTyped(a, b); err != nil || !d.Found || len(d.Inputs) != 0 {
		t.Fatal(d, err)
	}
	b = other()
	for _, e := range b.States[2].Steps {
		*e.Enabled = false
	}
	d, err := DiffTyped(a, b)
	if err != nil || !d.Found || len(d.Inputs) != 3 || string(d.Inputs[2]) != "0" {
		t.Fatal("tie order", d, err)
	}
	p, err := buildProduct(a, b)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.verify(map[pair]int{{"0", "0"}: 0}, -1); err == nil {
		t.Fatal("missed incomplete proof frontier")
	}
}
