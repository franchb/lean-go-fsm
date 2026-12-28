package main

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"

	"github.com/franchb/lean-go-fsm/fsmtest"
	"github.com/franchb/lean-go-fsm/internal/stateless"
)

func guardPoints(decls []stateless.Declaration) []uint8 {
	var thresholds []uint8
	collect := func(g stateless.Guard) {
		for _, c := range g {
			if c.Boolean == 0 {
				thresholds = append(thresholds, c.Value)
			}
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
	for _, d := range decls {
		collect(d.Guard)
		visit(d.Selector)
	}
	return fsmtest.BoundaryValues(thresholds...)
}

// Retain original public names. Synthetic Route IDs only locate the leaf
// selected by the same flattened table as import-stateless.
func guardTarget(h stateless.Hierarchy) func(string, int) (string, error) {
	type key struct{ leaf, event string }
	dest := map[key]string{}
	for _, r := range h.Rows {
		dest[key{r.Source, r.Event}] = r.Target
	}
	return func(leaf string, route int) (string, error) {
		if route < 0 {
			return leaf, nil
		}
		target, ok := dest[key{leaf, fmt.Sprintf("Route%d", route)}]
		if !ok {
			return "", fmt.Errorf("missing route %d in %q", route, leaf)
		}
		return target, nil
	}
}

func guardRows(h stateless.Hierarchy, points []uint8) (map[string][]fsmtest.GuardStep, error) {
	target := guardTarget(h)
	out := map[string][]fsmtest.GuardStep{}
	for _, d := range h.Dispatch {
		i := 0
		for _, interval := range d.Intervals {
			from := i
			for i < len(points) && int(points[i]) < interval.Limit {
				to, err := target(d.Leaf, interval.Route)
				if err != nil {
					return nil, err
				}
				step := fsmtest.GuardStep{Source: d.Leaf, Trigger: d.Event, Value: points[i], Target: to, Enabled: interval.Route >= 0}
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
		suite, _, err := typedGuardFixtures(h)
		if err != nil {
			return err
		}
		return json.NewEncoder(w).Encode(suite)
	}
	if !h.Guarded {
		return fmt.Errorf("guard-fixtures requires byte guards or dynamic selectors")
	}
	values := guardPoints(h.Declarations)
	rows, err := guardRows(h, values)
	if err != nil {
		return err
	}
	suite := fsmtest.GuardSuite{Schema: "lean-go-fsm/guard-fixtures/v1", Machine: h.Module, Initial: h.Initial}
	for _, v := range values {
		suite.Values = append(suite.Values, int(v))
	}
	suite.Cases, _ = guardTraces(h.Initial, rows, func(s fsmtest.GuardStep) (string, bool) { return s.Target, s.Enabled })
	return json.NewEncoder(w).Encode(suite)
}

func guardTraces[T any](initial string, rows map[string][]T, destination func(T) (string, bool)) ([][]T, map[string][]T) {
	var cases [][]T
	paths := map[string][]T{initial: nil}
	queue := []string{initial}
	for len(queue) > 0 {
		state := queue[0]
		queue = queue[1:]
		for _, step := range rows[state] {
			trace := append(slices.Clone(paths[state]), step)
			cases = append(cases, trace)
			target, enabled := destination(step)
			if _, seen := paths[target]; !seen && enabled {
				paths[target] = trace
				queue = append(queue, target)
			}
		}
	}
	return cases, paths
}

// Split at every boundary for this trigger, even on the flag branch where a
// guard short-circuits. This also exercises both sides of masked comparisons.
func guardClasses(event string, sig stateless.Signature, decls []stateless.Declaration) []fsmtest.GuardClass {
	flags := []*bool{nil}
	if sig.Flag {
		flags = []*bool{new(false), new(true)}
	}
	var points []uint8
	if sig.Byte {
		points = guardPoints(decls)
	}
	var classes []fsmtest.GuardClass
	for _, flag := range flags {
		input := fsmtest.TypedGuardInput{Trigger: event, Flag: flag}
		if !sig.Byte {
			classes = append(classes, fsmtest.GuardClass{TypedGuardInput: input})
		}
		for i, value := range points {
			limit := 256
			if i+1 < len(points) {
				limit = int(points[i+1])
			}
			input.Value = &value
			classes = append(classes, fsmtest.GuardClass{TypedGuardInput: input, Limit: limit})
		}
	}
	return classes
}

func typedGuardFixtures(h stateless.Hierarchy) (fsmtest.TypedGuardSuite, map[string][]fsmtest.TypedGuardStep, error) {
	suite := fsmtest.TypedGuardSuite{Schema: "lean-go-fsm/guard-fixtures/v2", Machine: h.Module, Initial: h.Initial}
	decls := map[string][]stateless.Declaration{}
	for _, d := range h.Declarations {
		decls[d.Event] = append(decls[d.Event], d)
	}
	classes := map[string][]fsmtest.GuardClass{}
	for _, e := range h.Events {
		classes[e] = guardClasses(e, h.Signatures[e], decls[e])
		suite.Classes = append(suite.Classes, classes[e]...)
	}
	target := guardTarget(h)
	rows := map[string][]fsmtest.TypedGuardStep{}
	for _, d := range h.Dispatch {
		for _, c := range classes[d.Event] {
			intervals := d.Intervals
			if c.Flag != nil && *c.Flag {
				intervals = d.WhenTrue
			}
			lo, hi := 0, 1
			if c.Value != nil {
				lo, hi = int(*c.Value), c.Limit
			}
			j := slices.IndexFunc(intervals, func(i stateless.Interval) bool { return lo < i.Limit })
			if j < 0 || hi > intervals[j].Limit {
				return suite, nil, fmt.Errorf("no single route for %q on %q in [%d,%d)", d.Leaf, d.Event, lo, hi)
			}
			route := intervals[j].Route
			to, err := target(d.Leaf, route)
			if err != nil {
				return suite, nil, err
			}
			rows[d.Leaf] = append(rows[d.Leaf], fsmtest.TypedGuardStep{
				TypedGuardInput: c.TypedGuardInput, Source: d.Leaf, Enabled: route >= 0, Target: to,
			})
		}
	}
	var paths map[string][]fsmtest.TypedGuardStep
	suite.Cases, paths = guardTraces(h.Initial, rows, func(s fsmtest.TypedGuardStep) (string, bool) { return s.Target, s.Enabled })
	return suite, paths, nil
}
