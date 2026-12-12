// Package temporal checks universal bounded progress in a finite Go machine.
// The successor function must be deterministic and enumerate all allowed edges.
// Include any history needed by the invariant in the comparable state.
package temporal

type Edge[S comparable, E any] struct {
	Event E
	To    S
}

type Problem string

const (
	Unsafe  Problem = "unsafe"
	DeadEnd Problem = "dead-end"
	Cycle   Problem = "cycle"
	Bound   Problem = "bound"
)

// Witness is a replayable path from the initial state. CycleStart indexes the
// first occurrence of the repeated state, or is -1 for other failures.
type Witness[S comparable, E any] struct {
	Problem    Problem
	States     []S
	Events     []E
	CycleStart int
}

// Check requires safety at every prefix through the first goal, and the goal
// within bound allowed steps on every maximal path. A nil witness means success.
// An empty set of successors at a non-goal fails even with budget remaining.
// The search stops expanding at a goal. Omit refused commands from next unless
// they are genuine steps that count against the bound.
func Check[S comparable, E any](start S, bound uint, next func(S) []Edge[S, E], safe, goal func(S) bool) *Witness[S, E] {
	active := make(map[S]int)
	// A successful visit also covers revisits with at least as much budget.
	passed := make(map[S]uint)
	path := Witness[S, E]{States: []S{start}, CycleStart: -1}
	var visit func(S, uint) Problem
	visit = func(s S, left uint) Problem {
		if !safe(s) {
			return Unsafe
		}
		if goal(s) {
			return ""
		}
		if i, ok := active[s]; ok {
			path.CycleStart = i
			return Cycle
		}
		if budget, ok := passed[s]; ok && budget <= left {
			return ""
		}
		edges := next(s)
		if len(edges) == 0 {
			return DeadEnd
		}
		if left == 0 {
			return Bound
		}
		active[s] = len(path.Events)
		for _, edge := range edges {
			path.Events = append(path.Events, edge.Event)
			path.States = append(path.States, edge.To)
			if p := visit(edge.To, left-1); p != "" {
				return p
			}
			path.Events = path.Events[:len(path.Events)-1]
			path.States = path.States[:len(path.States)-1]
		}
		delete(active, s)
		passed[s] = left
		return ""
	}
	path.Problem = visit(start, bound)
	if path.Problem == "" {
		return nil
	}
	return &path
}
