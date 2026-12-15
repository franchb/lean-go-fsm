package gotable

import (
	"fmt"
	"slices"
	"strconv"
)

// Number is the carrier for a finite register and its payloads.
type Number interface {
	~uint8 | ~uint16 | ~uint32 | ~uint64 | ~uint
}

// Value pairs a control or event label with a typed number.
type Value[K ~string, D Number] struct {
	Kind K `json:"kind"`
	N    D `json:"n"`
}

func (v Value[K, D]) Label() string {
	return string(v.Kind) + "V" + strconv.FormatUint(uint64(v.N), 10)
}

// Compare tests the incoming payload against the saved register.
type Compare string

const (
	Any          Compare = "any"
	Less         Compare = "lt"
	Equal        Compare = "eq"
	Greater      Compare = "gt"
	LessEqual    Compare = "le"
	GreaterEqual Compare = "ge"
	Different    Compare = "ne"
)

type Update string

const (
	Keep         Update = ""
	StorePayload Update = "payload"
	SetValue     Update = "constant"
)

// Guarded describes either an explicit refusal or a transition.
type Guarded[S, E, A ~string, D Number] struct {
	Source   S       `json:"source"`
	Event    E       `json:"event"`
	When     Compare `json:"when"`
	Refuse   bool    `json:"refuse,omitempty"`
	Target   S       `json:"target,omitempty"`
	Update   Update  `json:"update,omitempty"`
	Constant D       `json:"constant,omitempty"`
	Actions  []A     `json:"actions,omitempty"`
}

// DataChart lists the invariant as allowed control/value pairs. Every
// configuration and input must match exactly one row, including refusals.
type DataChart[S, E, A ~string, D Number] struct {
	Name    string                `json:"name"`
	Initial Value[S, D]           `json:"initial"`
	Configs []Value[S, D]         `json:"configs"`
	Inputs  []Value[E, D]         `json:"inputs"`
	Actions []A                   `json:"actions"`
	Rows    []Guarded[S, E, A, D] `json:"rows"`
}

type DataSpec struct {
	DataChart[string, string, string, uint64]
}

func (d *DataSpec) lower() (Table[string, string, string], error) { return d.build() }

func numeric[K ~string, D Number](v Value[K, D]) Value[string, uint64] {
	return Value[string, uint64]{string(v.Kind), uint64(v.N)}
}

// Table expands a finite declaration into an ordinary verifiable Go table.
func (c DataChart[S, E, A, D]) Table() (Table[string, string, string], error) {
	spec := &DataSpec{}
	spec.Name, spec.Initial, spec.Actions = c.Name, numeric(c.Initial), names(c.Actions)
	for _, s := range c.Configs {
		spec.Configs = append(spec.Configs, numeric(s))
	}
	for _, e := range c.Inputs {
		spec.Inputs = append(spec.Inputs, numeric(e))
	}
	for _, r := range c.Rows {
		spec.Rows = append(spec.Rows, Guarded[string, string, string, uint64]{
			Source: string(r.Source), Event: string(r.Event), When: r.When, Refuse: r.Refuse, Target: string(r.Target),
			Update: r.Update, Constant: uint64(r.Constant), Actions: names(r.Actions)})
	}
	t, err := spec.build()
	if err != nil {
		return Table[string, string, string]{}, err
	}
	t.Data = spec
	return t, nil
}

func (c DataChart[S, E, A, D]) build() (Table[string, string, string], error) {
	t := Table[string, string, string]{Name: c.Name, Initial: c.Initial.Label(), Actions: names(c.Actions)}
	for _, s := range c.Configs {
		t.States = append(t.States, s.Label())
	}
	for _, e := range c.Inputs {
		t.Events = append(t.Events, e.Label())
	}
	if _, err := t.Compile(); err != nil {
		return t, err
	}
	used := make([]bool, len(c.Rows))
	for _, s := range c.Configs {
		for _, e := range c.Inputs {
			index, err := c.selectRow(s, e)
			if err != nil {
				return t, err
			}
			used[index] = true
			r := c.Rows[index]
			if r.Refuse {
				if r.Target != "" || r.Update != Keep || len(r.Actions) > 0 || r.Constant != 0 {
					return t, fmt.Errorf("refusal %d carries effects", index)
				}
				continue
			}
			dst, err := r.destination(s.N, e.N)
			if err != nil {
				return t, err
			}
			if !slices.Contains(c.Configs, dst) {
				return t, fmt.Errorf("row %d breaks invariant at %s on %s", index, s.Label(), e.Label())
			}
			t.Rows = append(t.Rows, Row[string, string, string]{s.Label(), e.Label(), dst.Label(), names(r.Actions)})
		}
	}
	if i := slices.Index(used, false); i >= 0 {
		return t, fmt.Errorf("guard %d matches no input", i)
	}
	_, err := t.Compile()
	return t, err
}

func (c DataChart[S, E, A, D]) selectRow(s Value[S, D], e Value[E, D]) (int, error) {
	if s.Kind == "" || e.Kind == "" {
		return -1, fmt.Errorf("empty data label")
	}
	selected := -1
	for i, r := range c.Rows {
		if s.Kind != r.Source || e.Kind != r.Event {
			continue
		}
		if !r.When.accepts(uint64(e.N), uint64(s.N)) {
			continue
		}
		if selected >= 0 {
			return -1, fmt.Errorf("overlapping guards %d and %d at %s on %s", selected, i, s.Label(), e.Label())
		}
		selected = i
	}
	if selected < 0 {
		return -1, fmt.Errorf("guard gap at %s on %s", s.Label(), e.Label())
	}
	return selected, nil
}

func (op Compare) accepts(input, stored uint64) bool {
	switch op {
	case Any:
		return true
	case Less:
		return input < stored
	case Equal:
		return input == stored
	case Greater:
		return input > stored
	case LessEqual:
		return input <= stored
	case GreaterEqual:
		return input >= stored
	case Different:
		return input != stored
	default:
		return false
	}
}

func (r Guarded[S, E, A, D]) destination(saved, input D) (Value[S, D], error) {
	dst := Value[S, D]{r.Target, saved}
	if r.Update != SetValue && r.Constant != 0 {
		return dst, fmt.Errorf("unexpected constant")
	}
	switch r.Update {
	case Keep:
	case StorePayload:
		dst.N = input
	case SetValue:
		dst.N = r.Constant
	default:
		return dst, fmt.Errorf("unknown update %q", r.Update)
	}
	return dst, nil
}
