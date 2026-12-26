package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/franchb/lean-go-fsm/fsmtest"
	"github.com/franchb/lean-go-fsm/internal/stateless"
)

func guardPoints(h stateless.Hierarchy) []uint8 {
	var thresholds []uint8
	collect := func(g stateless.Guard) {
		for _, c := range g {
			thresholds = append(thresholds, c.Value)
		}
	}
	var visit func(*stateless.Selector)
	visit = func(s *stateless.Selector) {
		if s == nil {
			return
		}
		collect(s.Condition)
		visit(s.Yes)
		visit(s.No)
	}
	for _, d := range h.Declarations {
		collect(d.Guard)
		visit(d.Selector)
	}
	return fsmtest.BoundaryValues(thresholds...)
}

// Retain original public names. Synthetic Route IDs only locate the leaf
// selected by the same flattened table as import-stateless.
func guardRows(h stateless.Hierarchy, points []uint8) (map[string][]fsmtest.GuardStep, error) {
	type key struct{ leaf, event string }
	dest := map[key]string{}
	for _, r := range h.Rows {
		dest[key{r.Source, r.Event}] = r.Target
	}
	out := map[string][]fsmtest.GuardStep{}
	for _, d := range h.Dispatch {
		i := 0
		for _, interval := range d.Intervals {
			from := i
			for i < len(points) && int(points[i]) < interval.Limit {
				step := fsmtest.GuardStep{Source: d.Leaf, Trigger: d.Event, Value: points[i], Target: d.Leaf, Enabled: interval.Route >= 0}
				if step.Enabled {
					target, ok := dest[key{d.Leaf, fmt.Sprintf("Route%d", interval.Route)}]
					if !ok {
						return nil, fmt.Errorf("missing route %d in %q", interval.Route, d.Leaf)
					}
					step.Target = target
				}
				out[d.Leaf] = append(out[d.Leaf], step)
				i++
			}
			if i == from {
				return nil, fmt.Errorf("no boundary in %q on %q below %d", d.Leaf, d.Event, interval.Limit)
			}
		}
	}
	return out, nil
}

func guardFixtures(w io.Writer, filename, factory string) error {
	h, err := stateless.Parse(filename, factory)
	if err != nil {
		return err
	}
	if h.Signatures != nil {
		return fmt.Errorf("guard-fixtures requires a uniform byte input; per-trigger signatures are unsupported")
	}
	if !h.Guarded {
		return fmt.Errorf("guard-fixtures requires byte guards or dynamic selectors")
	}
	values := guardPoints(h)
	rows, err := guardRows(h, values)
	if err != nil {
		return err
	}
	suite := fsmtest.GuardSuite{Schema: "lean-go-fsm/guard-fixtures/v1", Machine: h.Module, Initial: h.Initial}
	for _, v := range values {
		suite.Values = append(suite.Values, int(v))
	}
	paths := map[string][]fsmtest.GuardStep{h.Initial: nil}
	queue := []string{h.Initial}
	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]
		for _, step := range rows[state] {
			trace := append(slices.Clone(paths[state]), step)
			suite.Cases = append(suite.Cases, trace)
			if _, seen := paths[step.Target]; !seen && step.Enabled {
				paths[step.Target] = trace
				queue = append(queue, step.Target)
			}
		}
	}
	return json.NewEncoder(w).Encode(suite)
}
