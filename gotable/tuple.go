package gotable

import (
	"fmt"
	"slices"
	"strconv"
)

// Tuple identifies a control configuration or input with a fixed number
// of unsigned fields, in the order declared by TupleChart.Fields.
type Tuple[K ~string, D Number] struct {
	Kind   K   `json:"kind"`
	Values []D `json:"values"`
}

func (v Tuple[K, D]) Label() string {
	label := []byte(v.Kind)
	for _, x := range v.Values {
		label = strconv.AppendUint(append(label, 'V'), uint64(x), 10)
	}
	return string(label)
}

// Assignment updates a single field from its corresponding payload or a constant.
type Assignment[D Number] struct {
	Op    Update `json:"op"`
	Value D      `json:"value,omitempty"`
}

// TupleRule matches the conjunction of the field comparisons. An omitted
// assignment list keeps the entire tuple. Refusals must be effect-free.
type TupleRule[S, E, A ~string, D Number] struct {
	Source  S               `json:"source"`
	Event   E               `json:"event"`
	When    []Compare       `json:"when"`
	Refuse  bool            `json:"refuse,omitempty"`
	Target  S               `json:"target,omitempty"`
	Set     []Assignment[D] `json:"set,omitempty"`
	Actions []A             `json:"actions,omitempty"`
}

// CaptureSource selects all named fields at one point in a decision.
type CaptureSource string

const (
	CaptureInput  CaptureSource = "input"
	CaptureBefore CaptureSource = "before"
	CaptureAfter  CaptureSource = "after"
)

// TupleBinding gives each occurrence of an action its phase and arguments.
type TupleBinding[A ~string] struct {
	Action A             `json:"action"`
	Phase  Phase         `json:"phase"`
	Source CaptureSource `json:"source"`
}

// TupleChart lists the legal joint configurations and concrete input domain.
type TupleChart[S, E, A ~string, D Number] struct {
	Name    string                  `json:"name"`
	Fields  []string                `json:"fields"`
	Initial Tuple[S, D]             `json:"initial"`
	Configs []Tuple[S, D]           `json:"configs"`
	Inputs  []Tuple[E, D]           `json:"inputs"`
	Actions []A                     `json:"actions"`
	Rows    []TupleRule[S, E, A, D] `json:"rows"`

	// Bindings opts into typed execution. Bind every action exactly once.
	Bindings []TupleBinding[A] `json:"bindings,omitempty"`
}

type TupleSpec = TupleChart[string, string, string, uint64]

func unsignedTuple[K ~string, D Number](v Tuple[K, D]) Tuple[string, uint64] {
	return Tuple[string, uint64]{Kind: string(v.Kind), Values: unsignedValues(v.Values)}
}

func unsignedTuples[K ~string, D Number](in []Tuple[K, D]) []Tuple[string, uint64] {
	out := make([]Tuple[string, uint64], len(in))
	for i, v := range in {
		out[i] = unsignedTuple(v)
	}
	return out
}

func unsignedRule[S, E, A ~string, D Number](r TupleRule[S, E, A, D]) TupleRule[string, string, string, uint64] {
	row := TupleRule[string, string, string, uint64]{Source: string(r.Source), Event: string(r.Event), When: slices.Clone(r.When), Target: string(r.Target), Refuse: r.Refuse, Actions: names(r.Actions)}
	for _, a := range r.Set {
		row.Set = append(row.Set, Assignment[uint64]{a.Op, uint64(a.Value)})
	}
	return row
}

// Table validates the entire product and retains the predicates for Lean.
func (c TupleChart[S, E, A, D]) Table() (Table[string, string, string], error) {
	spec := &TupleSpec{Name: c.Name, Fields: slices.Clone(c.Fields), Initial: unsignedTuple(c.Initial), Actions: names(c.Actions)}
	spec.Configs = unsignedTuples(c.Configs)
	spec.Inputs = unsignedTuples(c.Inputs)
	for _, r := range c.Rows {
		spec.Rows = append(spec.Rows, unsignedRule(r))
	}
	for _, b := range c.Bindings {
		spec.Bindings = append(spec.Bindings, TupleBinding[string]{string(b.Action), b.Phase, b.Source})
	}
	t, err := spec.lower()
	if err != nil {
		return Table[string, string, string]{}, err
	}
	t.Tuples = spec
	return t, nil
}

func tupleLabels[K ~string, D Number](vs []Tuple[K, D], width int) ([]string, error) {
	labels := make([]string, len(vs))
	for i, v := range vs {
		if v.Kind == "" || len(v.Values) != width {
			return nil, fmt.Errorf("invalid tuple %d, expected a label and %d fields", i, width)
		}
		labels[i] = v.Label()
	}
	return labels, nil
}

func (c TupleChart[S, E, A, D]) lower() (Table[string, string, string], error) {
	t := Table[string, string, string]{Name: c.Name, Initial: c.Initial.Label(), Actions: names(c.Actions)}
	width := len(c.Fields)
	if width < 2 || len(c.Initial.Values) != width {
		return t, fmt.Errorf("expected at least two fields and a matching initial tuple")
	}
	if _, err := inventory("field", c.Fields); err != nil {
		return t, err
	}
	var err error
	if t.States, err = tupleLabels(c.Configs, width); err != nil {
		return t, err
	}
	if t.Events, err = tupleLabels(c.Inputs, width); err != nil {
		return t, err
	}
	if _, err = t.Compile(); err != nil {
		return t, err
	}
	used := make([]bool, len(c.Rows))
	for _, s := range c.Configs {
		for _, e := range c.Inputs {
			i, err := c.choose(s, e)
			if err != nil {
				return t, err
			}
			used[i] = true
			row, err := c.Rows[i].assign(s, e)
			if err != nil {
				return t, fmt.Errorf("row %d: %w", i, err)
			}
			if c.Rows[i].Refuse {
				continue
			}
			if !slices.Contains(t.States, row.Target) {
				return t, fmt.Errorf("tuple invariant violated at %s on %s", s.Label(), e.Label())
			}
			t.Rows = append(t.Rows, row)
		}
	}
	if i := slices.Index(used, false); i >= 0 {
		return t, fmt.Errorf("unused tuple guard %d", i)
	}
	t.Executor, err = tuplePhases(c.Bindings)
	if err != nil {
		return t, err
	}
	_, err = t.Compile()
	return t, err
}

func tuplePhases[A ~string](bindings []TupleBinding[A]) (*Executor[string], error) {
	if len(bindings) == 0 {
		return nil, nil
	}
	executor := &Executor[string]{}
	for _, b := range bindings {
		switch b.Source {
		case CaptureInput, CaptureBefore, CaptureAfter:
			executor.Phases = append(executor.Phases, ActionPhase[string]{string(b.Action), b.Phase})
		default:
			return nil, fmt.Errorf("unknown capture source %q for action %q", b.Source, b.Action)
		}
	}
	return executor, nil
}

func (c TupleChart[S, E, A, D]) choose(s Tuple[S, D], e Tuple[E, D]) (int, error) {
	selected := -1
	for i, r := range c.Rows {
		if r.Source != s.Kind || r.Event != e.Kind {
			continue
		}
		if len(r.When) != len(c.Fields) {
			return -1, fmt.Errorf("wrong comparison count for tuple guard %d", i)
		}
		if !matchesFields(r.When, s.Values, e.Values) {
			continue
		}
		if selected >= 0 {
			return -1, fmt.Errorf("overlapping tuple guards %d and %d at %s on %s", selected, i, s.Label(), e.Label())
		}
		selected = i
	}
	if selected < 0 {
		return -1, fmt.Errorf("tuple guard gap at %s on %s", s.Label(), e.Label())
	}
	return selected, nil
}

func (r TupleRule[S, E, A, D]) assign(s Tuple[S, D], e Tuple[E, D]) (Row[string, string, string], error) {
	row := Row[string, string, string]{Source: s.Label(), Event: e.Label(), Actions: names(r.Actions)}
	if r.Refuse {
		if r.Target != "" || len(r.Set) > 0 || len(r.Actions) > 0 {
			return row, fmt.Errorf("tuple refusal carries effects")
		}
		return row, nil
	}
	values, err := r.updated(s.Values, e.Values)
	if err != nil {
		return row, err
	}
	row.Target = (Tuple[S, D]{r.Target, values}).Label()
	return row, nil
}

func matchesFields[D Number](ops []Compare, stored, input []D) bool {
	for i, op := range ops {
		if !op.accepts(uint64(input[i]), uint64(stored[i])) {
			return false
		}
	}
	return true
}

func (r TupleRule[S, E, A, D]) updated(stored, input []D) ([]D, error) {
	if len(r.Set) != 0 && len(r.Set) != len(stored) {
		return nil, fmt.Errorf("wrong assignment count")
	}
	dst := slices.Clone(stored)
	for j, a := range r.Set {
		field := Guarded[S, E, A, D]{Update: a.Op, Constant: a.Value}
		value, err := field.destination(stored[j], input[j])
		if err != nil {
			return nil, err
		}
		dst[j] = value.N
	}
	return dst, nil
}
