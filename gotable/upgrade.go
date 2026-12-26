package gotable

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
)

// ErrIncompatible means the candidate removed or changed existing behavior.
var ErrIncompatible = errors.New("incompatible Go table upgrade")

// Change identifies the exact existing operation whose behavior changed.
type Change struct {
	State, Event  string
	Before, After Result
}

// Result is an observable dispatch using the public Go labels.
type Result struct {
	Enabled bool
	Target  string
	Actions []string
}

func (c *Change) Error() string {
	return fmt.Sprintf("%v at %q on %q: %+v became %+v", ErrIncompatible, c.State, c.Event, c.Before, c.After)
}
func (c *Change) Unwrap() error { return ErrIncompatible }

func retained[T ~string](kind string, before, after []T) error {
	for _, v := range before {
		if !slices.Contains(after, v) {
			return fmt.Errorf("%w: missing %s %q", ErrIncompatible, kind, v)
		}
	}
	return nil
}

func compatibleLayout(old, next *Layout) error {
	if old == nil && next == nil {
		return nil
	}
	if old == nil || next == nil {
		return fmt.Errorf("%w: changed hierarchy kind", ErrIncompatible)
	}
	if (old.Guards == nil) != (next.Guards == nil) || old.Guards != nil && !slices.Equal(old.Guards.Fields, next.Guards.Fields) {
		return fmt.Errorf("%w: changed hierarchical guard fields", ErrIncompatible)
	}
	for _, timer := range old.Timers {
		if !slices.Contains(next.Timers, timer) {
			return fmt.Errorf("%w: changed timer %q", ErrIncompatible, timer.Timeout)
		}
	}
	for _, node := range old.Nodes {
		if !slices.Equal(old.Paths[node.ID], next.Paths[node.ID]) {
			return fmt.Errorf("%w: changed ancestry for %q", ErrIncompatible, node.ID)
		}
	}
	return nil
}

func compatibleDeclaration[S, E, A ~string](old, next Table[S, E, A]) error {
	if err := compatibleFields(old.Tuples, next.Tuples); err != nil {
		return err
	}
	if old.Calls != nil && len(old.Calls.Child.Timers) > 0 && (next.Calls == nil || !slices.Equal(old.Calls.Child.Timers, next.Calls.Child.Timers)) {
		return fmt.Errorf("%w: changed child timer bindings", ErrIncompatible)
	}
	if err := compatibleLayout(old.Hierarchy, next.Hierarchy); err != nil {
		return err
	}
	return old.Executor.compatible(next.Executor)
}

func behavior[S, E, A ~string](old, next Table[S, E, A], before, after *Machine[S, E, A]) error {
	if old.Name != next.Name || old.Initial != next.Initial || !slices.Equal(old.Startup, next.Startup) {
		return fmt.Errorf("%w: changed machine name, initial state or startup", ErrIncompatible)
	}
	if err := retained("state", old.States, next.States); err != nil {
		return err
	}
	if err := retained("event", old.Events, next.Events); err != nil {
		return err
	}
	if err := retained("action", old.Actions, next.Actions); err != nil {
		return err
	}
	if err := compatibleDeclaration(old, next); err != nil {
		return err
	}
	if err := before.compatibleOutcomes(after, old.Outcomes); err != nil {
		return err
	}
	for _, s := range old.States {
		for _, e := range old.Events {
			dst, a, ok := before.Step(s, e)
			target, b, enabled := after.Step(s, e)
			if dst != target || ok != enabled || !slices.Equal(a, b) {
				return &Change{string(s), string(e), Result{ok, string(dst), names(a)}, Result{enabled, string(target), names(b)}}
			}
		}
	}
	return nil
}

// Upgrade checks all existing state/event pairs, including refusals.
// It returns a candidate carrying the prior safety, progress and coverage
// obligations, checked over the expanded alphabet. Persist that effective
// declaration with Write as the baseline for the next upgrade.
func Upgrade[S, E, A ~string](old, next Table[S, E, A]) (Table[S, E, A], error) {
	var zero Table[S, E, A]
	if _, err := old.Check(); err != nil {
		return zero, fmt.Errorf("invalid baseline: %w", err)
	}
	before, err := old.Compile()
	if err != nil {
		return zero, err
	}
	after, err := next.Compile()
	if err != nil {
		return zero, err
	}
	if err := behavior(old, next, before, after); err != nil {
		return zero, err
	}
	props, err := expandRules(old.Properties)
	if err != nil {
		return zero, err
	}
	rules, err := expandRules(next.Properties)
	if err != nil {
		return zero, err
	}
	for _, p := range rules {
		if !slices.ContainsFunc(props, func(q Property) bool { return reflect.DeepEqual(p, q) }) {
			props = append(props, p)
		}
	}
	progress := slices.Clone(old.Progress)
	for _, p := range next.Progress {
		if !slices.ContainsFunc(progress, func(q ProgressRule) bool { return reflect.DeepEqual(p, q) }) {
			progress = append(progress, p)
		}
	}
	next.Properties, next.Progress = props, progress
	next.StrictCoverage = old.StrictCoverage || next.StrictCoverage
	if _, err := next.Check(); err != nil {
		return zero, fmt.Errorf("%w: %w", ErrIncompatible, err)
	}
	return next, nil
}
