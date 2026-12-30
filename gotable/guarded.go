package gotable

import (
	"fmt"
	"slices"
)

// GuardedHandler is tested at its declaring node before any ancestor.
// A miss continues lookup. Refuse blocks fallback without consuming the event.
// Internal keeps Source active and enters a proper descendant directly.
// Stay, Resume, Internal and Refuse are mutually exclusive.
type GuardedHandler[S, E, A ~string, D Number] struct {
	TupleRule[S, E, A, D]
	Stay     bool `json:"stay,omitempty"`
	Resume   bool `json:"resume,omitempty"`
	Internal bool `json:"internal,omitempty"`
}

// GuardedChart combines one active hierarchy and finite unsigned fields.
type GuardedChart[S, E, A ~string, D Number] struct {
	Name        string
	Initial     S
	Nodes       []Node[S, A]
	Actions     []A
	Fields      []string
	InitialData []D
	Domain      [][]D
	Inputs      []Tuple[E, D]
	Handlers    []GuardedHandler[S, E, A, D]
	// Timers reserve one input kind each, with exactly one concrete payload.
	// The timeout inherits from Owner and preserves the saved fields.
	Timers []Timer[S, E, A]
	Limit  int
	// Executor splits the lifecycle selected for each reachable data and history configuration.
	Executor *Executor[A]
	// Bindings declares phases and named projections instead of Executor.
	Bindings []GuardBinding[A]
}

type guardRule = GuardedHandler[string, string, string, uint64]

// GuardLayout preserves the predicates before expansion for independent replay.
type GuardLayout struct {
	Bindings []GuardBinding[string]  `json:"bindings,omitempty"`
	Fields   []string                `json:"fields"`
	Initial  []uint64                `json:"initial"`
	Domain   [][]uint64              `json:"domain"`
	Inputs   []Tuple[string, uint64] `json:"inputs"`
	Rules    []guardRule             `json:"rules"`
}

func unsignedValues[D Number](xs []D) []uint64 {
	result := make([]uint64, len(xs))
	for i, x := range xs {
		result[i] = uint64(x)
	}
	return result
}

// Flatten enumerates only reachable combinations of leaf, history and data.
func (c GuardedChart[S, E, A, D]) Flatten() (Table[string, string, string], error) {
	guards := &GuardLayout{Fields: slices.Clone(c.Fields), Initial: unsignedValues(c.InitialData), Inputs: unsignedTuples(c.Inputs)}
	for _, v := range c.Domain {
		guards.Domain = append(guards.Domain, unsignedValues(v))
	}
	for _, h := range c.Handlers {
		guards.Rules = append(guards.Rules, guardRule{
			TupleRule: unsignedRule(h.TupleRule), Stay: h.Stay, Resume: h.Resume, Internal: h.Internal,
		})
	}
	l := &Layout{Nodes: normalizedNodes(c.Nodes), Initial: string(c.Initial), Limit: c.Limit, Guards: guards}
	for _, timer := range c.Timers {
		if err := l.addTimer(timer.spec()); err != nil {
			return Table[string, string, string]{}, err
		}
	}
	executor, err := c.bindGuards(guards)
	if err != nil {
		return Table[string, string, string]{}, err
	}
	return l.guardedTable(c.Name, names(c.Actions), executor)
}

func (l *Layout) checkGuardLayout() error {
	if len(l.Handlers) != 0 || len(l.Guards.Fields) == 0 {
		return fmt.Errorf("guarded chart requires fields and cannot mix unguarded handlers")
	}
	return l.checkTimers()
}

func (l *Layout) guardedTable(name string, actions []string, executor *Executor[string]) (Table[string, string, string], error) {
	d := l.Guards
	t := Table[string, string, string]{Name: name, Hierarchy: l, Actions: actions, Executor: executor}
	if err := l.checkGuardLayout(); err != nil {
		return t, err
	}
	if _, err := inventory("field", d.Fields); err != nil {
		return t, err
	}
	events, err := tupleLabels(d.Inputs, len(d.Fields))
	if err != nil {
		return t, err
	}
	t.Events = events
	g, err := l.compile(events, actions)
	if err != nil {
		return t, err
	}
	if err = g.indexGuards(actions); err != nil {
		return t, err
	}
	if err = expand(&t, g); err != nil {
		return t, err
	}
	_, err = t.Compile()
	return t, err
}

type selection struct {
	node, event, data string
}
type resolved struct {
	rule   guardRule
	values []uint64
}

func dataKey(v []uint64) string { return (Tuple[string, uint64]{Values: v}).Label() }

func (g *graph) indexGuards(actions []string) error {
	d := g.l.Guards
	domain := map[string]bool{}
	for _, xs := range d.Domain {
		if len(xs) != len(d.Fields) || domain[dataKey(xs)] {
			return fmt.Errorf("invalid or duplicate guard tuple %v", xs)
		}
		domain[dataKey(xs)] = true
	}
	if !domain[dataKey(d.Initial)] {
		return fmt.Errorf("initial data outside domain")
	}
	known, _ := inventory("action", actions)
	g.guards = map[selection]resolved{}
	for i, r := range d.Rules {
		if err := g.indexRule(r, known, domain); err != nil {
			return fmt.Errorf("guard %d: %w", i, err)
		}
	}
	return nil
}

func (g graph) indexRule(r guardRule, known map[string]bool, domain map[string]bool) error {
	d := g.l.Guards
	if len(r.When) != len(d.Fields) {
		return fmt.Errorf("wrong guard width")
	}
	if r.Refuse && (r.Stay || r.Resume || r.Internal || r.Target != "" || len(r.Actions)+len(r.Set) > 0) {
		return fmt.Errorf("refusal must be silent")
	}
	h := r.handler()
	if err := g.validateHandler(h, []string{r.Event}, known); err != nil {
		return err
	}
	matched := false
	for _, v := range d.Domain {
		for _, e := range d.Inputs {
			if e.Kind != r.Event || !matchesFields(r.When, v, e.Values) {
				continue
			}
			matched = true
			k := selection{r.Source, e.Label(), dataKey(v)}
			if _, ok := g.guards[k]; ok {
				return fmt.Errorf("overlapping guards at %q on %q for %v", r.Source, k.event, v)
			}
			next, err := r.updated(v, e.Values)
			if err != nil {
				return err
			}
			if !domain[dataKey(next)] {
				return fmt.Errorf("guard update leaves domain at %v", next)
			}
			g.guards[k] = resolved{r, next}
		}
	}
	if !matched {
		return fmt.Errorf("guard matches no declared tuple")
	}
	return nil
}

func (r GuardedHandler[S, E, A, D]) handler() Handler[S, E, A] {
	return Handler[S, E, A]{
		Source: r.Source, Event: r.Event, Target: r.Target, Actions: r.Actions,
		Stay: r.Stay || r.Refuse, Resume: r.Resume, Internal: r.Internal,
	}
}

func withValues(s Configuration, v []uint64) Configuration {
	s.Data = v
	s.Label += dataKey(v)
	return s
}

func (g graph) guardStep(s Configuration, e string) (Configuration, []string, bool) {
	path := g.l.Paths[s.Leaf]
	for i := len(path) - 1; i >= 0; i-- {
		hit, ok := g.guards[selection{path[i], e, dataKey(s.Data)}]
		if !ok {
			continue
		}
		if hit.rule.Refuse {
			break
		}
		if hit.rule.Stay {
			return withValues(g.config(s.Leaf, s.Memory), hit.values), hit.rule.Actions, true
		}
		dst, actions := g.move(s, hit.rule.handler(), path[:i])
		return withValues(dst, hit.values), actions, true
	}
	return s, nil, false
}
