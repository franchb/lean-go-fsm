package gotable

import (
	"fmt"
	"slices"
)

// Derived tables travel with their declarative inputs. Rebuild on import
// and after edits so the reference interpreter checks the same declaration
// that appears in the Lean contract.
type declaration interface {
	lower() (Table[string, string, string], error)
}

func (t Table[S, E, A]) checkDeclaration() error {
	var inputs []declaration
	if t.Calls != nil {
		inputs = append(inputs, t.Calls)
	}
	if t.Requests != nil {
		inputs = append(inputs, t.Requests)
	}
	if t.Data != nil {
		inputs = append(inputs, t.Data)
	}
	if t.Parallel != nil {
		inputs = append(inputs, t.Parallel)
	}
	if t.Tuples != nil {
		inputs = append(inputs, t.Tuples)
	}
	switch len(inputs) {
	case 0:
		return nil
	case 1:
		return t.matches(inputs[0])
	default:
		return fmt.Errorf("conflicting table declarations")
	}
}

func (t Table[S, E, A]) matches(d declaration) error {
	want, err := d.lower()
	if err != nil {
		return err
	}
	if t.Tuples != nil && ((t.Executor == nil) != (want.Executor == nil) ||
		t.Executor != nil && !slices.Equal(t.Executor.declaration().Phases, want.Executor.Phases)) {
		return fmt.Errorf("tuple executor does not match its bindings")
	}
	if t.Hierarchy != nil || string(t.Initial) != want.Initial ||
		!slices.Equal(names(t.States), want.States) || !slices.Equal(names(t.Events), want.Events) ||
		!slices.Equal(names(t.Actions), want.Actions) || !slices.Equal(names(t.Startup), want.Startup) ||
		len(t.Rows) != len(want.Rows) {
		return fmt.Errorf("derived table does not match its declaration")
	}
	for i, row := range t.Rows {
		r := want.Rows[i]
		if string(row.Source) != r.Source || string(row.Event) != r.Event || string(row.Target) != r.Target || !slices.Equal(names(row.Actions), r.Actions) {
			return fmt.Errorf("row %d does not match its declaration", i)
		}
	}
	return nil
}
