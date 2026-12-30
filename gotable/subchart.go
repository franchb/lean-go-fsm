package gotable

import (
	"fmt"
	"slices"
)

// Return names the parent destination and the actions following owner exit.
type Return[S, A ~string] struct {
	Target  S   `json:"target"`
	Actions []A `json:"actions"`
}

// Call binds one named site to an entry, a total return map and optional
// owner handlers. A child handler, even a silent stay, takes precedence.
type Call[S, E, A, In, Out ~string] struct {
	Site       string               `json:"site"`
	Source     S                    `json:"source"`
	Event      E                    `json:"event"`
	Entry      In                   `json:"entry"`
	Actions    []A                  `json:"actions"`
	OwnerEntry []A                  `json:"ownerEntry"`
	OwnerExit  []A                  `json:"ownerExit"`
	Returns    map[Out]Return[S, A] `json:"returns"`
	Fallback   map[E]Return[S, A]   `json:"fallback"`
}

// Subchart connects one reusable hierarchy to multiple call sites in a
// flat parent. The child alphabet includes parent events and actions.
type Subchart[S, E, A, In, Out ~string] struct {
	Name    string
	Initial S
	States  []S
	Rows    []Row[S, E, A]
	Child   Chart[S, E, A]
	Entries map[In]S
	Exits   map[S]Out
	Calls   []Call[S, E, A, In, Out]
	Limit   int

	// Executor places parent and child actions on one commit boundary.
	Executor *Executor[A]
}

type siteBinding = Call[string, string, string, string, string]

// CallSpec is the normalized source of the composed machine.
type CallSpec struct {
	Name    string                        `json:"name"`
	Initial string                        `json:"initial"`
	States  []string                      `json:"states"`
	Events  []string                      `json:"events"`
	Actions []string                      `json:"actions"`
	Rows    []Row[string, string, string] `json:"rows"`
	Child   Layout                        `json:"child"`
	Entries map[string]string             `json:"entries"`
	Exits   map[string]string             `json:"exits"`
	Calls   []siteBinding                 `json:"calls"`
	Limit   int                           `json:"limit"`
}

func routes[K, S, A ~string](in map[K]Return[S, A]) map[string]Return[string, string] {
	out := map[string]Return[string, string]{}
	for k, r := range in {
		out[string(k)] = Return[string, string]{string(r.Target), names(r.Actions)}
	}
	return out
}

func (c Call[S, E, A, In, Out]) normalize() siteBinding {
	return siteBinding{Site: c.Site, Source: string(c.Source), Event: string(c.Event), Entry: string(c.Entry),
		Actions: names(c.Actions), OwnerEntry: names(c.OwnerEntry), OwnerExit: names(c.OwnerExit), Returns: routes(c.Returns), Fallback: routes(c.Fallback)}
}

// Flatten retains the caller and all child history in each active state.
func (c Subchart[S, E, A, In, Out]) Flatten() (Table[string, string, string], error) {
	var zero Table[string, string, string]
	if c.Child.Executor != nil {
		return zero, fmt.Errorf("declare Executor on the composed Subchart instead of embedding a child executor")
	}
	if len(c.Child.Properties) != 0 || c.Child.StrictCoverage {
		return zero, fmt.Errorf("attach obligations to the composed table")
	}
	spec := &CallSpec{Name: c.Name, Initial: string(c.Initial), States: names(c.States), Events: names(c.Child.Events), Actions: names(c.Child.Actions), Limit: c.Limit,
		Child:   c.Child.layout(),
		Entries: map[string]string{}, Exits: map[string]string{}}
	if err := c.Child.bindTimers(&spec.Child); err != nil {
		return zero, err
	}
	for port, s := range c.Entries {
		spec.Entries[string(port)] = string(s)
	}
	for s, out := range c.Exits {
		spec.Exits[string(s)] = string(out)
	}
	for _, r := range c.Rows {
		spec.Rows = append(spec.Rows, Row[string, string, string]{string(r.Source), string(r.Event), string(r.Target), names(r.Actions)})
	}
	for _, site := range c.Calls {
		spec.Calls = append(spec.Calls, site.normalize())
	}
	t, err := spec.lower()
	if err != nil {
		return zero, err
	}
	t.Calls = spec
	if c.Executor != nil {
		t.Executor = c.Executor.declaration()
		// lower just built the rows from spec. Check the complete action
		// lists, including lifecycle calls crossing the owner boundary.
		if _, err := t.compileFlat(); err != nil {
			return zero, err
		}
	}
	return t, nil
}

type Activation struct {
	Site string
	Configuration
}

type CallGraph struct {
	*CallSpec
	Tree     *Layout
	Outcomes []string
	Active   []Activation
	table    Table[string, string, string]
	graph    graph
}

func (c *CallSpec) lower() (Table[string, string, string], error) {
	product, err := c.Expand()
	if err != nil {
		return Table[string, string, string]{}, fmt.Errorf("compose %q: %w", c.Name, err)
	}
	return product.table, nil
}

// Expand rebuilds all reachable child activations from the named ports.
// The template uses the same location labels to decode stored configurations.
func (c *CallSpec) Expand() (*CallGraph, error) {
	if len(c.Calls) == 0 || len(c.Entries) == 0 || len(c.Exits) == 0 || c.Limit < 0 || c.Child.Guards != nil || c.Child.HasCompletion() {
		return nil, fmt.Errorf("invalid subchart declaration")
	}
	if err := c.validateTimers(); err != nil {
		return nil, err
	}
	tree := &Layout{Timers: c.Child.Timers, Nodes: c.Child.Nodes, Initial: c.Child.Initial, Handlers: c.Child.Handlers, Limit: c.Child.Limit}
	g, err := tree.compile(c.Events, c.Actions)
	if err != nil {
		return nil, err
	}
	p := &CallGraph{CallSpec: c, Tree: tree, graph: g, table: Table[string, string, string]{Name: c.Name, Initial: c.Initial, States: slices.Clone(c.States), Events: slices.Clone(c.Events), Actions: slices.Clone(c.Actions), Rows: slices.Clone(c.Rows)}}
	if _, err = p.table.Compile(); err != nil {
		return nil, err
	}
	if err = p.validatePorts(); err != nil {
		return nil, err
	}
	known := map[string]bool{}
	for _, a := range c.Actions {
		known[a] = true
	}
	seen := map[string]bool{}
	for _, site := range c.Calls {
		if seen[site.Site] || !validLabel(site.Site) {
			return nil, fmt.Errorf("invalid or duplicate site %q", site.Site)
		}
		seen[site.Site] = true
		if err = p.bind(site, known); err != nil {
			return nil, fmt.Errorf("site %q: %w", site.Site, err)
		}
	}
	if _, err = p.table.Compile(); err != nil {
		return nil, err
	}
	return p, nil
}

func (p *CallGraph) validatePorts() error {
	for node, out := range p.Exits {
		if !slices.Contains(p.Tree.Leaves, node) || !validLabel(out) {
			return fmt.Errorf("invalid exit %q", node)
		}
		if !slices.Contains(p.Outcomes, out) {
			p.Outcomes = append(p.Outcomes, out)
		}
	}
	slices.Sort(p.Outcomes)
	for port, node := range p.Entries {
		if !validLabel(port) || !slices.Contains(p.Tree.Leaves, node) || p.Exits[node] != "" {
			return fmt.Errorf("entry %q must name a live leaf", port)
		}
	}
	return nil
}

func (p *CallGraph) validateSite(site siteBinding, known map[string]bool) error {
	if !slices.Contains(p.States, site.Source) || p.Entries[site.Entry] == "" {
		return fmt.Errorf("unknown parent source or entry")
	}
	if len(site.Returns) != len(p.Outcomes) {
		return fmt.Errorf("expected one return per outcome")
	}
	if err := checkActions(known, site.OwnerExit); err != nil {
		return err
	}
	for _, out := range p.Outcomes {
		r, ok := site.Returns[out]
		if !ok || !slices.Contains(p.States, r.Target) {
			return fmt.Errorf("missing or invalid return for %q", out)
		}
		if err := checkActions(known, r.Actions); err != nil {
			return err
		}
	}
	for e, r := range site.Fallback {
		if !slices.Contains(p.Events, e) || !slices.Contains(p.States, r.Target) {
			return fmt.Errorf("invalid fallback for %q", e)
		}
		if err := checkActions(known, r.Actions); err != nil {
			return err
		}
	}
	return nil
}

func (p *CallGraph) bind(site siteBinding, known map[string]bool) error {
	if err := p.validateSite(site, known); err != nil {
		return err
	}
	start := p.graph.config(p.Entries[site.Entry], make([]string, len(p.Tree.Owners)))
	first := len(p.Active)
	visited := map[string]bool{}
	limit := p.Limit
	if limit == 0 {
		limit = p.Child.Limit
	}
	if limit == 0 {
		limit = 4096
	}
	activate := func(s Configuration) (string, error) {
		s.Label = fmt.Sprintf("site_%x_%x", site.Site, s.Label)
		if !visited[s.Label] {
			if len(p.Active) >= limit {
				return "", fmt.Errorf("subchart limit %d exceeded", limit)
			}
			visited[s.Label] = true
			p.Active = append(p.Active, Activation{site.Site, s})
			p.table.States = append(p.table.States, s.Label)
		}
		return s.Label, nil
	}
	dst, err := activate(start)
	if err != nil {
		return err
	}
	actions := slices.Concat(site.Actions, site.OwnerEntry, p.graph.enter(p.Tree.Paths[start.Leaf]))
	p.table.Rows = append(p.table.Rows, Row[string, string, string]{site.Source, site.Event, dst, actions})
	for i := first; i < len(p.Active); i++ {
		src := p.Active[i]
		for _, e := range p.Events {
			target, log, ok := p.step(site, src.Configuration, e)
			if !ok {
				continue
			}
			label := target.Label
			if target.Leaf != "" {
				label, err = activate(target)
				if err != nil {
					return err
				}
			}
			p.table.Rows = append(p.table.Rows, Row[string, string, string]{src.Label, e, label, log})
		}
	}
	return nil
}

func (p *CallGraph) step(site siteBinding, s Configuration, e string) (Configuration, []string, bool) {
	// Recompute the local label so a stay does not encode the site twice.
	local := p.graph.config(s.Leaf, s.Memory)
	next, log, ok := p.graph.step(local, e)
	route, fallback := site.Fallback[e]
	if ok {
		out, done := p.Exits[next.Leaf]
		if !done {
			return next, log, true
		}
		route = site.Returns[out]
	} else if !fallback {
		return Configuration{}, nil, false
	}
	path := p.Tree.Paths[next.Leaf]
	for i := len(path) - 1; i >= 0; i-- {
		log = append(log, p.graph.nodes[path[i]].Exit...)
	}
	return Configuration{Label: route.Target}, slices.Concat(log, site.OwnerExit, route.Actions), true
}
