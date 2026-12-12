package temporal

import "slices"

// Incomplete means the finite search could not finish under its state limit.
// It is neither a progress proof nor a counterexample.
const Incomplete Problem = "incomplete"

// Progress describes a failed or incomplete universal eventuality check.
// A cycle can refute universal progress even when some path exits to a goal.
type Progress[S comparable, E any] struct {
	Witness[S, E]
	CanReachGoal bool
}

type frame[S comparable, E any] struct {
	edges []Edge[S, E]
}

// Eventually checks that every maximal path discharges the initial obligation.
// Stop expanding when pending becomes false. Supply all allowed steps, with
// no fairness assumption, and include outstanding work in state identity.
// Use zero for no state limit on a known finite graph. A nil result means all
// paths respond. States must be reflexive, comparable values.
func Eventually[S comparable, E any](start S, next func(S) []Edge[S, E], pending func(S) bool, maxStates int) *Progress[S, E] {
	visited := map[S]bool{}
	active := map[S]int{}
	parents := map[S][]S{}
	var goals []S
	var stack []frame[S, E]
	path := Witness[S, E]{States: []S{start}, CycleStart: -1}
	var loop *Progress[S, E]

	// Every stack frame retains only the unexplored suffix of its adjacency
	// list. A completed vertex need not be searched again from a different path.
	for len(path.States) > 0 {
		s := path.States[len(path.States)-1]
		if len(stack) < len(path.States) {
			if s != s || maxStates != 0 && len(visited) >= maxStates {
				path.Problem = Incomplete
				return &Progress[S, E]{Witness: path}
			}
			visited[s] = true
			active[s] = len(stack)
			var edges []Edge[S, E]
			if pending(s) {
				edges = slices.Clone(next(s))
				if len(edges) == 0 {
					path.Problem = DeadEnd
					return &Progress[S, E]{Witness: path}
				}
			} else {
				goals = append(goals, s)
			}
			stack = append(stack, frame[S, E]{edges})
		}
		top := &stack[len(stack)-1]
		if len(top.edges) == 0 {
			delete(active, s)
			stack = stack[:len(stack)-1]
			path.States = path.States[:len(path.States)-1]
			if len(path.Events) > 0 {
				path.Events = path.Events[:len(path.Events)-1]
			}
			continue
		}
		e := top.edges[0]
		top.edges = top.edges[1:]
		parents[e.To] = append(parents[e.To], s)
		if i, onPath := active[e.To]; onPath && loop == nil {
			loop = &Progress[S, E]{Witness: Witness[S, E]{
				Problem: Cycle, CycleStart: i,
				States: append(slices.Clone(path.States), e.To),
				Events: append(slices.Clone(path.Events), e.Event),
			}}
		}
		if !visited[e.To] {
			path.Events = append(path.Events, e.Event)
			path.States = append(path.States, e.To)
		}
	}
	if loop != nil {
		loop.CanReachGoal = canExit(loop.States[loop.CycleStart], parents, goals)
	}
	return loop
}

// Work backwards over all edges, including those inspected after the first
// back edge. The guarantee is existential and implies no scheduler fairness.
func canExit[S comparable](state S, parents map[S][]S, queue []S) bool {
	seen := map[S]bool{}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		if s == state {
			return true
		}
		if seen[s] {
			continue
		}
		seen[s] = true
		queue = append(queue, parents[s]...)
	}
	return false
}
