package gotable

import (
	"fmt"
	"slices"
	"strings"
)

// Automatic is a Done or Always rule. It targets a node by ordinary
// descent, or uses Internal to retain Source and enter a proper descendant.
// Stay consumes a notification without re-entering the final child.
type Automatic[S, A ~string] struct {
	Source   S    `json:"source"`
	Target   S    `json:"target,omitempty"`
	Actions  []A  `json:"actions,omitempty"`
	Stay     bool `json:"stay,omitempty"`
	Internal bool `json:"internal,omitempty"`
}

func normalizedAutomatic[S, A ~string](rules []Automatic[S, A]) []Automatic[string, string] {
	out := make([]Automatic[string, string], len(rules))
	for i, r := range rules {
		out[i] = Automatic[string, string]{
			Source: string(r.Source), Target: string(r.Target), Actions: names(r.Actions),
			Stay: r.Stay, Internal: r.Internal,
		}
	}
	return out
}

// HasCompletion reports whether this layout needs the settling interpreter.
func (l *Layout) HasCompletion() bool {
	return len(l.Final)+len(l.Done)+len(l.Always) > 0
}

// AutomaticRank counts the remaining microsteps with and without a pending
// completion. Import reconstructs these witnesses from the declarations.
type AutomaticRank struct {
	Leaf           string
	Clear, Pending int
}

// Automatic rules can update history, but their targets never depend on it.
// This projection gives the same next leaf and notification for every memory.
type microstate struct {
	leaf    string
	pending bool
}

type automaticStep struct {
	rule Handler[string, string, string]
	next microstate
}

func (g graph) indexAutomatic(trigger string, rules []Automatic[string, string], actions map[string]bool) (map[string]Handler[string, string, string], error) {
	index := map[string]Handler[string, string, string]{}
	for _, r := range rules {
		h := Handler[string, string, string]{Source: r.Source, Event: trigger, Target: r.Target, Actions: r.Actions, Stay: r.Stay, Internal: r.Internal}
		if err := g.validateHandler(h, []string{trigger}, actions); err != nil {
			return nil, fmt.Errorf("%s at %q: %w", trigger, r.Source, err)
		}
		if _, ok := index[r.Source]; ok {
			return nil, fmt.Errorf("duplicate %s rule at %q", trigger, r.Source)
		}
		index[r.Source] = h
	}
	return index, nil
}

func (g *graph) compileAutomatic(actions map[string]bool) error {
	l := g.l
	if l.Guards != nil {
		return fmt.Errorf("guarded charts cannot declare completion rules")
	}
	final, err := inventory("final child", l.Final)
	if err != nil {
		return err
	}
	parents := map[string]bool{}
	for _, leaf := range l.Final {
		n := g.nodes[leaf]
		if n.Parent == "" || n.Initial != "" {
			return fmt.Errorf("final child %q must be a leaf with a parent", leaf)
		}
		parents[n.Parent] = true
	}
	done, err := g.indexAutomatic("done", l.Done, actions)
	if err != nil {
		return err
	}
	for _, r := range l.Done {
		if !parents[r.Source] {
			return fmt.Errorf("done source %q has no direct final child", r.Source)
		}
	}
	always, err := g.indexAutomatic("always", l.Always, actions)
	if err != nil {
		return err
	}
	g.final, g.auto = final, map[microstate]automaticStep{}
	for _, leaf := range l.Leaves {
		// Even a missing Done handler consumes the pending notification.
		h, ok := done[g.nodes[leaf].Parent]
		if !final[leaf] || !ok {
			h = Handler[string, string, string]{Stay: true}
		}
		g.addAutomatic(microstate{leaf, true}, h)
		for _, node := range slices.Backward(l.Paths[leaf]) {
			if h, ok := always[node]; ok {
				g.addAutomatic(microstate{leaf, false}, h)
				break
			}
		}
	}
	return g.rankAutomatic()
}

func (g graph) addAutomatic(s microstate, h Handler[string, string, string]) {
	next := microstate{leaf: s.leaf}
	if !h.Stay {
		next.leaf = g.l.Defaults[h.Target]
		next.pending = g.final[next.leaf]
	}
	g.auto[s] = automaticStep{h, next}
}

func (g graph) rankAutomatic() error {
	rank := map[microstate]int{}
	for _, leaf := range g.l.Leaves {
		clear, pending := microstate{leaf, false}, microstate{leaf, true}
		for _, start := range []microstate{clear, pending} {
			if err := g.rankPath(start, rank); err != nil {
				return err
			}
		}
		g.l.Ranks = append(g.l.Ranks, AutomaticRank{leaf, rank[clear], rank[pending]})
	}
	return nil
}

// Walk to a stable state or an already ranked tail. A repeated microstate
// on this path gives a closed cycle, including single-rule self-loops.
func (g graph) rankPath(s microstate, rank map[microstate]int) error {
	var path []microstate
	seen := map[microstate]int{}
	for {
		if _, ok := rank[s]; ok {
			break
		}
		if j, loop := seen[s]; loop {
			var cycle []string
			for _, p := range append(path[j:], s) {
				label := p.leaf
				if p.pending {
					label += " (pending)"
				}
				cycle = append(cycle, label)
			}
			return fmt.Errorf("automatic cycle: %s", strings.Join(cycle, " -> "))
		}
		step, ok := g.auto[s]
		if !ok {
			rank[s] = 0
			break
		}
		seen[s] = len(path)
		path = append(path, s)
		s = step.next
	}
	for _, p := range slices.Backward(path) {
		rank[p] = rank[g.auto[p].next] + 1
	}
	return nil
}

// Called only on entry, including startup. External stays and refusals keep
// the already settled source without raising the same notification again.
func (g graph) settle(s Configuration, actions []string) (Configuration, []string) {
	p := microstate{s.Leaf, g.final[s.Leaf]}
	for {
		step, ok := g.auto[p]
		if !ok {
			return s, actions
		}
		h := step.rule
		if h.Stay {
			actions = append(actions, h.Actions...)
		} else {
			path := g.l.Paths[h.Source]
			next, out := g.move(s, h, path[:len(path)-1])
			s, actions = next, append(actions, out...)
		}
		p = step.next
	}
}
