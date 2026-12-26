package gotable

import (
	"fmt"
	"slices"
)

// FieldChange identifies the first incompatible tuple position (zero-based).
// Empty names indicate a missing field or a missing tuple schema.
type FieldChange struct {
	Index         int
	Before, After string
}

func (c *FieldChange) Error() string {
	reason := fmt.Sprintf("changed from %q to %q", c.Before, c.After)
	if c.After == "" {
		reason = fmt.Sprintf("%q is missing", c.Before)
	} else if c.Before == "" {
		reason = fmt.Sprintf("%q was added", c.After)
	}
	return fmt.Sprintf("%v: tuple field %d %s", ErrIncompatible, c.Index, reason)
}
func (c *FieldChange) Unwrap() error { return ErrIncompatible }

func compatibleFields(a, b *TupleSpec) error {
	if a == nil && b == nil {
		return nil
	}
	var old, next []string
	if a != nil {
		old = a.Fields
	}
	if b != nil {
		next = b.Fields
	}
	for i := 0; i < max(len(old), len(next)); i++ {
		var x, y string
		if i < len(old) {
			x = old[i]
		}
		if i < len(next) {
			y = next[i]
		}
		if x != y {
			return &FieldChange{i, x, y}
		}
	}
	if a != nil && b != nil {
		return compatibleBindings(a.Bindings, b.Bindings)
	}
	return nil
}

func compatibleBindings(old, next []TupleBinding[string]) error {
	sources := make(map[string]CaptureSource, len(next))
	for _, binding := range next {
		sources[binding.Action] = binding.Source
	}
	for _, binding := range old {
		if sources[binding.Action] != binding.Source {
			return fmt.Errorf("%w: changed capture source for action %q from %q to %q", ErrIncompatible, binding.Action, binding.Source, sources[binding.Action])
		}
	}
	return nil
}

func reorder[T any](vs []T, indices []int) []T {
	if len(vs) == 0 {
		return nil
	}
	result := make([]T, len(indices))
	for i, j := range indices {
		result[i] = vs[j]
	}
	return result
}

// InFieldOrder puts a valid chart in the requested wire order, preserving
// each field's name, data, comparison and assignment together. Pass the
// baseline fields, then check the result with Upgrade before deploying.
func (c TupleChart[S, E, A, D]) InFieldOrder(fields ...string) (TupleChart[S, E, A, D], error) {
	var zero TupleChart[S, E, A, D]
	if _, err := c.Table(); err != nil {
		return zero, err
	}
	if len(fields) != len(c.Fields) {
		return zero, fmt.Errorf("expected %d field names", len(c.Fields))
	}
	if _, err := inventory("field", fields); err != nil {
		return zero, err
	}
	indices := make([]int, len(fields))
	for i, name := range fields {
		indices[i] = slices.Index(c.Fields, name)
		if indices[i] < 0 {
			return zero, fmt.Errorf("unknown field %q", name)
		}
	}
	c.Fields = slices.Clone(fields)
	c.Bindings = slices.Clone(c.Bindings)
	c.Initial.Values = reorder(c.Initial.Values, indices)
	c.Configs = slices.Clone(c.Configs)
	for i, v := range c.Configs {
		c.Configs[i].Values = reorder(v.Values, indices)
	}
	c.Inputs = slices.Clone(c.Inputs)
	for i, v := range c.Inputs {
		c.Inputs[i].Values = reorder(v.Values, indices)
	}
	c.Rows = slices.Clone(c.Rows)
	for i, r := range c.Rows {
		c.Rows[i].When = reorder(r.When, indices)
		c.Rows[i].Set = reorder(r.Set, indices)
		c.Rows[i].Actions = slices.Clone(r.Actions)
	}
	return c, nil
}
