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
	switch {
	case (t.Requests != nil && t.Data != nil) || (t.Parallel != nil && (t.Requests != nil || t.Data != nil)):
		return fmt.Errorf("conflicting table declarations")
	case t.Parallel != nil:
		return t.matches(t.Parallel)
	case t.Requests != nil:
		return t.matches(t.Requests)
	case t.Data != nil:
		return t.matches(t.Data)
	default:
		return nil
	}
}

func (t Table[S, E, A]) matches(d declaration) error {
	want, err := d.lower()
	if err != nil {
		return err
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
