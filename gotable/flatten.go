package gotable

import (
	"fmt"
	"slices"
	"strings"
)

// Omit empty slots from names. Encode owner and saved node separately so
// changing declaration order cannot change persisted configuration IDs.
func (g graph) config(leaf string, memory []string) Configuration {
	var id strings.Builder
	id.WriteString(leaf)
	for i, saved := range memory {
		if saved != "" {
			fmt.Fprintf(&id, "__h_%x_%x", g.l.Owners[i], saved)
		}
	}
	return Configuration{Label: id.String(), Leaf: leaf, Memory: memory}
}

func (g graph) enter(path []string) []string {
	var actions []string
	for _, id := range path {
		actions = append(actions, g.nodes[id].Entry...)
	}
	return actions
}

func (g graph) step(s Configuration, e string) (Configuration, []string, bool) {
	if g.l.Guards != nil {
		return g.guardStep(s, e)
	}
	path := g.l.Paths[s.Leaf]
	for i := len(path) - 1; i >= 0; i-- {
		h, ok := g.rules[key[string, string]{path[i], e}]
		if !ok {
			continue
		}
		if h.Stay {
			return s, h.Actions, true
		}
		next, actions := g.move(s, h, path[:i])
		next, actions = g.settle(next, actions)
		return next, actions, true
	}
	return s, nil, false
}

func (g graph) move(s Configuration, h Handler[string, string, string], ancestors []string) (Configuration, []string) {
	keep := 0
	if h.Internal {
		// A validated internal target lies strictly below the handler.
		// Re-enter even shared descendants, retaining only through Source.
		keep = len(ancestors) + 1
	} else {
		dest := g.l.Paths[h.Target]
		for keep < len(ancestors) && keep < len(dest)-1 && ancestors[keep] == dest[keep] {
			keep++
		}
	}
	path := g.l.Paths[s.Leaf]
	memory := slices.Clone(s.Memory)
	var actions []string
	for i := len(path) - 1; i >= keep; i-- {
		node := g.nodes[path[i]]
		actions = append(actions, node.Exit...)
		if slot, ok := g.l.Slots[node.ID]; ok {
			memory[slot] = s.Leaf
			if node.History == Shallow {
				memory[slot] = path[i+1]
			}
		}
	}
	target := h.Target
	if h.Resume {
		if saved := memory[g.l.Slots[target]]; saved != "" {
			target = saved
		}
	}
	leaf := g.l.Defaults[target]
	actions = append(actions, h.Actions...)
	actions = append(actions, g.enter(g.l.Paths[leaf][keep:])...)
	return g.config(leaf, memory), actions
}

func typedLabels[A ~string](xs []string) []A {
	values := make([]A, len(xs))
	for i, x := range xs {
		values[i] = A(x)
	}
	return values
}

func expand[E, A ~string](t *Table[string, E, A], g graph) error {
	limit := g.l.Limit
	if limit == 0 {
		limit = 4096
	}
	initial := g.config(g.l.Defaults[g.l.Initial], make([]string, len(g.l.Owners)))
	if g.l.Guards != nil {
		initial = withValues(initial, g.l.Guards.Initial)
	}
	initial, startup := g.settle(initial, g.enter(g.l.Paths[initial.Leaf]))
	t.Initial = initial.Label
	t.Startup = typedLabels[A](startup)
	g.l.Configs = []Configuration{initial}
	seen := map[string]bool{initial.Label: true}
	for i := 0; i < len(g.l.Configs); i++ {
		s := g.l.Configs[i]
		t.States = append(t.States, s.Label)
		for _, e := range t.Events {
			next, actions, ok := g.step(s, string(e))
			if !ok {
				continue
			}
			if !seen[next.Label] {
				if len(g.l.Configs) >= limit {
					return fmt.Errorf("exceeded %d reachable chart configurations", limit)
				}
				g.l.Configs = append(g.l.Configs, next)
				seen[next.Label] = true
			}
			t.Rows = append(t.Rows, Row[string, E, A]{s.Label, e, next.Label, typedLabels[A](actions)})
		}
	}
	return nil
}

// Recompute the chart from its declarations before using any imported rows.
func restoreLayout(t *Table[string, string, string]) error {
	l := t.Hierarchy
	if l == nil {
		return nil
	}
	chart := Chart[string, string, string]{Name: t.Name, Initial: l.Initial, Nodes: l.Nodes, Events: t.Events, Actions: t.Actions, Handlers: l.Handlers, Limit: l.Limit,
		Final: l.Final, Done: l.Done, Always: l.Always}
	var actual Table[string, string, string]
	var err error
	if l.Guards != nil {
		actual, err = l.guardedTable(t.Name, t.Actions, t.Executor)
	} else {
		actual, err = chart.Flatten()
	}
	if err != nil {
		return err
	}
	if !slices.Equal(t.Events, actual.Events) || t.Initial != actual.Initial || !slices.Equal(t.States, actual.States) || !slices.Equal(t.Startup, actual.Startup) ||
		!slices.EqualFunc(t.Rows, actual.Rows, func(a, b Row[string, string, string]) bool {
			return a.Source == b.Source && a.Event == b.Event && a.Target == b.Target && slices.Equal(a.Actions, b.Actions)
		}) {
		return fmt.Errorf("flat rows disagree with chart declarations")
	}
	if err := l.checkTimers(); err != nil {
		return err
	}
	actual.Hierarchy.Timers = l.Timers
	t.Hierarchy = actual.Hierarchy
	return nil
}
