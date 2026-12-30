package gotable

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// History is the memory policy of one composite. The zero value is stateless.
type History string

const (
	Shallow History = "shallow"
	Deep    History = "deep"
)

// Node declares a leaf or composite. Each composite names an immediate
// initial child. Entry and exit actions keep declaration order.
type Node[S, A ~string] struct {
	ID      S       `json:"id"`
	Parent  S       `json:"parent,omitempty"`
	Initial S       `json:"initial,omitempty"`
	History History `json:"history,omitempty"`
	Entry   []A     `json:"entry,omitempty"`
	Exit    []A     `json:"exit,omitempty"`
}

// Handler defaults to an external transition. Stay handles the event without
// a target. Resume enters a target through its shallow or deep history slot.
// Internal keeps Source active and enters a proper descendant directly.
// Stay, Resume and Internal are mutually exclusive.
type Handler[S, E, A ~string] struct {
	Source   S    `json:"source"`
	Event    E    `json:"event"`
	Target   S    `json:"target,omitempty"`
	Actions  []A  `json:"actions,omitempty"`
	Stay     bool `json:"stay,omitempty"`
	Resume   bool `json:"resume,omitempty"`
	Internal bool `json:"internal,omitempty"`
}

// Chart describes a single active path. Flatten explores only reachable
// configurations. Limit defaults to 4096, and exceeding it fails generation.
type Chart[S, E, A ~string] struct {
	Name     string
	Initial  S
	Nodes    []Node[S, A]
	Events   []E
	Actions  []A
	Timers   []Timer[S, E, A]
	Handlers []Handler[S, E, A]
	// Entering a Final leaf offers Done once to its immediate parent.
	// Always runs innermost first after pending notifications are consumed.
	Final          []S
	Done           []Automatic[S, A]
	Always         []Automatic[S, A]
	Properties     []Property
	StrictCoverage bool
	Limit          int
	// Executor checks the startup path and every reachable lifecycle list.
	Executor *Executor[A]
}

// Configuration records a leaf and its remembered visits in slot order.
type Configuration struct {
	Data        []uint64
	Label, Leaf string
	Memory      []string
}

// Layout keeps the original declarations for independent Lean interpretation.
// Read recomputes the derived paths, slots and configurations.
type Layout struct {
	Guards   *GuardLayout                      `json:"guards,omitempty"`
	Timers   []TimerSpec                       `json:"timers,omitempty"`
	Initial  string                            `json:"initial"`
	Nodes    []Node[string, string]            `json:"nodes"`
	Handlers []Handler[string, string, string] `json:"handlers"`
	Final    []string                          `json:"final,omitempty"`
	Done     []Automatic[string, string]       `json:"done,omitempty"`
	Always   []Automatic[string, string]       `json:"always,omitempty"`
	Limit    int                               `json:"limit,omitempty"`
	Ranks    []AutomaticRank                   `json:"-"`
	Paths    map[string][]string               `json:"-"`
	Defaults map[string]string                 `json:"-"`
	Slots    map[string]int                    `json:"-"`
	Owners   []string                          `json:"-"`
	Leaves   []string                          `json:"-"`
	Configs  []Configuration                   `json:"-"`
}

func (c Chart[S, E, A]) Generate(ctx context.Context, modelDir, packageDir string) error {
	t, err := c.Flatten()
	if err != nil {
		return err
	}
	return t.Generate(ctx, modelDir, packageDir)
}

// Flatten returns a regular table with stable configuration labels. Attach
// progress goals to the flattened table using the desired configuration IDs.
func (c Chart[S, E, A]) Flatten() (Table[string, E, A], error) {
	layout := c.layout()
	l := &layout
	if err := c.bindTimers(l); err != nil {
		return Table[string, E, A]{}, err
	}
	out := Table[string, E, A]{Name: c.Name, Events: slices.Clone(c.Events), Actions: slices.Clone(c.Actions), Properties: slices.Clone(c.Properties), StrictCoverage: c.StrictCoverage, Hierarchy: l}
	if c.Executor != nil {
		executor := *c.Executor
		executor.Phases = slices.Clone(executor.Phases)
		out.Executor = &executor
	}
	graph, err := l.compile(names(c.Events), names(c.Actions))
	if err != nil {
		return Table[string, E, A]{}, err
	}
	if err := expand(&out, graph); err != nil {
		return Table[string, E, A]{}, err
	}
	if _, err := out.Compile(); err != nil {
		return Table[string, E, A]{}, err
	}
	return out, nil
}

func (c Chart[S, E, A]) layout() Layout {
	l := Layout{Initial: string(c.Initial), Nodes: normalizedNodes(c.Nodes), Limit: c.Limit,
		Final: names(c.Final), Done: normalizedAutomatic(c.Done), Always: normalizedAutomatic(c.Always)}
	for _, h := range c.Handlers {
		l.Handlers = append(l.Handlers, Handler[string, string, string]{
			Source: string(h.Source), Event: string(h.Event), Target: string(h.Target),
			Actions: names(h.Actions), Stay: h.Stay, Resume: h.Resume, Internal: h.Internal,
		})
	}
	return l
}

func normalizedNodes[S, A ~string](nodes []Node[S, A]) []Node[string, string] {
	out := make([]Node[string, string], len(nodes))
	for i, n := range nodes {
		out[i] = Node[string, string]{string(n.ID), string(n.Parent), string(n.Initial), n.History, names(n.Entry), names(n.Exit)}
	}
	return out
}

type graph struct {
	final  map[string]bool
	auto   map[microstate]automaticStep
	guards map[selection]resolved
	l      *Layout
	nodes  map[string]Node[string, string]
	rules  map[key[string, string]]Handler[string, string, string]
}

func (l *Layout) compile(events, actions []string) (graph, error) {
	g := graph{l: l, nodes: make(map[string]Node[string, string]), rules: make(map[key[string, string]]Handler[string, string, string])}
	if l.Limit < 0 {
		return g, fmt.Errorf("negative configuration limit")
	}
	known, err := inventory("action", actions)
	if err != nil {
		return g, err
	}
	var ids []string
	parents := map[string]bool{}
	for _, n := range l.Nodes {
		if strings.Contains(n.ID, "__h_") {
			return g, fmt.Errorf("reserved history separator in %q", n.ID)
		}
		if err := checkActions(known, n.Entry); err != nil {
			return g, err
		}
		if err := checkActions(known, n.Exit); err != nil {
			return g, err
		}
		ids = append(ids, n.ID)
		g.nodes[n.ID] = n
		parents[n.Parent] = true
	}
	if _, err := inventory("node", ids); err != nil {
		return g, err
	}
	if err := g.paths(parents); err != nil {
		return g, err
	}
	if err := g.handlers(events, known); err != nil {
		return g, err
	}
	if l.HasCompletion() {
		if err := g.compileAutomatic(known); err != nil {
			return g, err
		}
	}
	return g, nil
}

func (g graph) paths(parents map[string]bool) error {
	l := g.l
	l.Paths = map[string][]string{}
	l.Defaults = map[string]string{}
	l.Slots = map[string]int{}
	if _, ok := g.nodes[l.Initial]; !ok {
		return fmt.Errorf("unknown initial node %q", l.Initial)
	}
	for _, n := range l.Nodes {
		if parents[n.ID] {
			child, ok := g.nodes[n.Initial]
			if !ok || child.Parent != n.ID {
				return fmt.Errorf("expected initial child of %q", n.ID)
			}
		} else {
			if n.Initial != "" || n.History != "" {
				return fmt.Errorf("leaf %q cannot have children or history", n.ID)
			}
			l.Leaves = append(l.Leaves, n.ID)
		}
		if n.History != "" {
			if n.History != Shallow && n.History != Deep {
				return fmt.Errorf("unknown history mode %q", n.History)
			}
			l.Owners = append(l.Owners, n.ID)
		}
		var path []string
		for id := n.ID; id != ""; id = g.nodes[id].Parent {
			if _, ok := g.nodes[id]; !ok {
				return fmt.Errorf("unknown parent %q", id)
			}
			if len(path) >= len(l.Nodes) {
				return fmt.Errorf("parent cycle at %q", id)
			}
			path = append(path, id)
		}
		slices.Reverse(path)
		l.Paths[n.ID] = path
	}
	slices.Sort(l.Owners)
	for i, owner := range l.Owners {
		l.Slots[owner] = i
	}
	for _, n := range l.Nodes {
		leaf := n.ID
		for g.nodes[leaf].Initial != "" {
			leaf = g.nodes[leaf].Initial
		}
		l.Defaults[n.ID] = leaf
	}
	return nil
}

func (g graph) handlers(events []string, actions map[string]bool) error {
	for _, r := range g.l.Handlers {
		if err := g.validateHandler(r, events, actions); err != nil {
			return err
		}
		k := key[string, string]{r.Source, r.Event}
		if _, dup := g.rules[k]; dup {
			return fmt.Errorf("duplicate handler %q on %q", r.Source, r.Event)
		}
		g.rules[k] = r
	}
	return nil
}

func (g graph) validateHandler(r Handler[string, string, string], events []string, actions map[string]bool) error {
	if _, ok := g.nodes[r.Source]; !ok || !slices.Contains(events, r.Event) {
		return fmt.Errorf("unknown handler source or event %q on %q", r.Source, r.Event)
	}
	if err := checkActions(actions, r.Actions); err != nil {
		return err
	}
	if r.Internal {
		if r.Stay || r.Resume || r.Source == r.Target || !slices.Contains(g.l.Paths[r.Target], r.Source) {
			return fmt.Errorf("internal handler at %q on %q requires a direct move to a proper descendant, got %q", r.Source, r.Event, r.Target)
		}
		return nil
	}
	if r.Stay {
		if r.Target != "" || r.Resume {
			return fmt.Errorf("stay cannot have a destination")
		}
	} else if dest, ok := g.nodes[r.Target]; !ok || r.Resume && dest.History == "" {
		return fmt.Errorf("invalid destination %q", r.Target)
	}
	return nil
}

func (c Chart[S, E, A]) bindTimers(l *Layout) error {
	for _, d := range c.Timers {
		if err := l.addTimer(d.spec()); err != nil {
			return err
		}
	}
	return l.checkTimers()
}
