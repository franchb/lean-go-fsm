package gotable

import (
	"fmt"
	"io"
	"reflect"
	"slices"
)

// GuardArgument names a field in a handler's Arguments value. Field is an
// existing chart field. Source selects the event, old state or successor.
type GuardArgument struct {
	Name   string        `json:"name"`
	Source CaptureSource `json:"source"`
	Field  string        `json:"field"`
}

// GuardBinding projects named arguments for every occurrence of one action.
// Arguments may use different sources, including the same field twice.
type GuardBinding[A ~string] struct {
	Action    A               `json:"action"`
	Phase     Phase           `json:"phase"`
	Arguments []GuardArgument `json:"arguments"`
}

func (c GuardedChart[S, E, A, D]) bindGuards(d *GuardLayout) (*Executor[string], error) {
	if len(c.Bindings) == 0 {
		return c.Executor.declaration(), nil
	}
	if c.Executor != nil {
		return nil, fmt.Errorf("guard bindings already declare executor phases")
	}
	executor := &Executor[string]{}
	for _, b := range c.Bindings {
		d.Bindings = append(d.Bindings, GuardBinding[string]{string(b.Action), b.Phase, slices.Clone(b.Arguments)})
		executor.Phases = append(executor.Phases, ActionPhase[string]{string(b.Action), b.Phase})
	}
	return executor, nil
}

// The same named argument may be used by several actions. It occurs at most
// once per action, and all names must remain distinct as exported Go fields.
func (d *GuardLayout) argumentNames() ([]string, error) {
	if _, err := exportedNames(d.Fields, "TupleInput"); err != nil {
		return nil, err
	}
	var names []string
	known := map[string]bool{}
	for _, b := range d.Bindings {
		if len(b.Arguments) == 0 {
			return nil, fmt.Errorf("missing guard arguments for %q", b.Action)
		}
		seen := map[string]bool{}
		for _, a := range b.Arguments {
			if seen[a.Name] || !slices.Contains(d.Fields, a.Field) {
				return nil, fmt.Errorf("invalid or duplicate guard argument %q for %q from field %q", a.Name, b.Action, a.Field)
			}
			switch a.Source {
			case CaptureInput, CaptureBefore, CaptureAfter:
			default:
				return nil, fmt.Errorf("unknown guard capture source %q for %q", a.Source, b.Action)
			}
			if !known[a.Name] {
				names = append(names, a.Name)
			}
			known[a.Name], seen[a.Name] = true, true
		}
	}
	return exportedNames(names)
}

func (d *GuardLayout) checkBindings(executor *Executor[string]) error {
	if executor == nil || len(d.Bindings) != len(executor.Phases) {
		return fmt.Errorf("expected one guard binding per executor action")
	}
	phases := make(map[string]Phase, len(executor.Phases))
	for _, p := range executor.Phases {
		phases[p.Action] = p.Phase
	}
	for _, b := range d.Bindings {
		if phase, ok := phases[b.Action]; !ok || phase != b.Phase {
			return fmt.Errorf("guard binding disagrees with executor phase for %q", b.Action)
		}
		delete(phases, b.Action)
	}
	_, err := d.argumentNames()
	return err
}

func (d *GuardLayout) compatibleArguments(next *GuardLayout) error {
	if d == nil && next == nil {
		return nil
	}
	if d == nil || next == nil || !slices.Equal(d.Fields, next.Fields) {
		return fmt.Errorf("%w: changed hierarchical guard fields", ErrIncompatible)
	}
	for _, b := range d.Bindings {
		i := slices.IndexFunc(next.Bindings, func(n GuardBinding[string]) bool { return b.Action == n.Action })
		if i < 0 || !slices.Equal(b.Arguments, next.Bindings[i].Arguments) {
			return fmt.Errorf("%w: changed guard arguments for %q", ErrIncompatible, b.Action)
		}
	}
	return nil
}

// WriteNamed writes the typed event companion for a guarded chart with
// Bindings. Inspect reports the leaf and fields. The effect plan saves the
// complete source configuration, including history, for later validation.
func (c GuardedChart[S, E, A, D]) WriteNamed(w io.Writer, pkg, path string) error {
	t, err := c.Flatten()
	if err != nil {
		return err
	}
	d := t.Hierarchy.Guards
	if len(d.Bindings) == 0 {
		return fmt.Errorf("guarded WriteNamed requires bindings")
	}
	arguments, err := d.argumentNames()
	if err != nil {
		return err
	}
	api := namedAPI{Package: pkg, Path: path, Type: reflect.TypeFor[D]().Kind().String(),
		FieldNames: d.Fields, Inputs: d.Inputs, Arguments: arguments}
	for _, s := range t.Hierarchy.Configs {
		api.Configs = append(api.Configs, namedConfig{s.Label, s.Leaf, s.Data})
	}
	for _, b := range d.Bindings {
		api.Bindings = append(api.Bindings, namedBinding{Action: b.Action, Phase: b.Phase, Arguments: b.Arguments})
	}
	return api.write(w)
}

func (t Table[S, E, A]) checkGuardExecutor() error {
	l := t.Hierarchy
	if l == nil || l.Guards == nil {
		return nil
	}
	if len(l.Guards.Bindings) != 0 {
		if err := l.Guards.checkBindings(t.Executor.declaration()); err != nil {
			return err
		}
	}
	if t.Executor == nil {
		return nil
	}
	return l.checkGuardLayout()
}
