package replay

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
)

// TypedWitness reports the first mismatch in breadth-first order. An empty
// trace with Found set indicates different initial views.
type TypedWitness struct {
	Found  bool              `json:"found"`
	Inputs []json.RawMessage `json:"inputs"`
	Old    *TypedObservation `json:"old,omitempty"`
	New    *TypedObservation `json:"new,omitempty"`
}
type TypedObservation struct {
	State   string            `json:"state"`
	Data    json.RawMessage   `json:"data"`
	Enabled *bool             `json:"enabled,omitempty"`
	Reason  *string           `json:"reason,omitempty"`
	Effects []json.RawMessage `json:"effects"`
}
type pair struct{ left, right string }
type vertex struct {
	key                  pair
	parent, input, depth int
}
type product struct {
	a, b  typedIndex
	remap []int
}

func buildProduct(old, next TypedTable) (product, error) {
	a, err := indexTyped(old)
	if err != nil {
		return product{}, fmt.Errorf("old table: %w", err)
	}
	b, err := indexTyped(next)
	if err != nil {
		return product{}, fmt.Errorf("new table: %w", err)
	}
	if len(old.Inputs) != len(next.Inputs) {
		return product{}, fmt.Errorf("different typed input domains")
	}
	p := product{a, b, make([]int, len(old.Inputs))}
	for key, i := range a.columns {
		j, ok := b.columns[key]
		if !ok {
			return product{}, fmt.Errorf("new table missing input %s", key)
		}
		p.remap[i] = j
	}
	return p, nil
}

func (ix typedIndex) observe(id string, col int) (string, TypedObservation) {
	s := ix.states[id]
	if col < 0 {
		return id, TypedObservation{State: s.State, Data: s.Data}
	}
	e := s.Steps[col]
	dest := ix.states[e.Target]
	effects := make([]json.RawMessage, len(e.Effects))
	for i, raw := range e.Effects {
		effects[i], _ = normalized(raw)
	} // validated by indexTyped
	return dest.ID, TypedObservation{dest.State, dest.Data, e.Enabled, e.Reason, effects}
}

func (p product) edge(k pair, col int) (pair, TypedObservation, TypedObservation) {
	j := col
	if col >= 0 {
		j = p.remap[col]
	}
	l, a := p.a.observe(k.left, col)
	r, b := p.b.observe(k.right, j)
	return pair{l, r}, a, b
}

// Check the finite distance certificate used by the Lean contract. For
// a mismatch at depth n, all edges at smaller positive depths must agree.
// For an equivalence report every discovered edge must be closed.
func (p product) verify(depth map[pair]int, bound int) error {
	for k, d := range depth {
		if bound >= 0 && d+1 >= bound {
			continue
		}
		for col := range p.remap {
			dest, a, b := p.edge(k, col)
			cost, seen := depth[dest]
			if !seen || cost > d+1 || !reflect.DeepEqual(a, b) {
				return fmt.Errorf("invalid typed search certificate at depth %d", d)
			}
		}
	}
	return nil
}

// Replay the emitted wire inputs independently of the BFS predecessors.
func (p product) replayPath(root pair, path []json.RawMessage) (TypedWitness, error) {
	at := root
	for i, input := range path {
		key, err := normalized(input)
		if err != nil {
			return TypedWitness{}, err
		}
		col, ok := p.a.columns[string(key)]
		if !ok {
			return TypedWitness{}, fmt.Errorf("unknown witness input at %d", i)
		}
		next, l, r := p.edge(at, col)
		if !reflect.DeepEqual(l, r) {
			if i != len(path)-1 {
				return TypedWitness{}, fmt.Errorf("witness diverged before final step")
			}
			return TypedWitness{true, path, &l, &r}, nil
		}
		at = next
	}
	return TypedWitness{}, fmt.Errorf("witness did not distinguish the tables")
}

// DiffTyped compares every reachable pair on the same finite input domain.
// Ties use the old table's input order. Different internal state IDs are
// allowed, provided the public views and subsequent behavior agree.
func DiffTyped(old, next TypedTable) (TypedWitness, error) {
	p, err := buildProduct(old, next)
	if err != nil {
		return TypedWitness{}, err
	}
	root := pair{old.Initial, next.Initial}
	_, a, b := p.edge(root, -1)
	if !reflect.DeepEqual(a, b) {
		return TypedWitness{true, []json.RawMessage{}, &a, &b}, nil
	}
	nodes := []vertex{{root, -1, -1, 0}}
	depth := map[pair]int{root: 0}
	for i := 0; i < len(nodes); i++ {
		v := nodes[i]
		for col, input := range old.Inputs {
			dest, left, right := p.edge(v.key, col)
			if !reflect.DeepEqual(left, right) {
				path := []json.RawMessage{input}
				for n := v; n.parent >= 0; n = nodes[n.parent] {
					path = append(path, old.Inputs[n.input])
				}
				slices.Reverse(path)
				if err := p.verify(depth, len(path)); err != nil {
					return TypedWitness{}, err
				}
				return p.replayPath(root, path)
			}
			if _, seen := depth[dest]; !seen {
				depth[dest] = v.depth + 1
				nodes = append(nodes, vertex{dest, i, col, v.depth + 1})
			}
		}
	}
	if err := p.verify(depth, -1); err != nil {
		return TypedWitness{}, err
	}
	return TypedWitness{Inputs: []json.RawMessage{}}, nil
}
