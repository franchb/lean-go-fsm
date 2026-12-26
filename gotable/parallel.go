package gotable

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Proposal requests one optional exclusive resource during this event.
type Proposal[S, E, A ~string] struct {
	Source  S      `json:"source"`
	Event   E      `json:"event"`
	Target  S      `json:"target"`
	Claim   string `json:"claim,omitempty"`
	Actions []A    `json:"actions"`
}

// Region has one local transition per state/event and an absorbing final state.
type Region[S, E, A ~string] struct {
	Name    string              `json:"name"`
	States  []S                 `json:"states"`
	Initial S                   `json:"initial"`
	Final   S                   `json:"final"`
	Rows    []Proposal[S, E, A] `json:"rows"`
}

// Parallel broadcasts an event to all regions. Earlier regions win ties.
// Complete is reserved for the transition that finishes all regions.
type Parallel[S, E, A ~string] struct {
	// ReachableLimit enables breadth-first discovery from the initial
	// configuration. Zero retains the complete Cartesian product.
	ReachableLimit int               `json:"reachableLimit,omitempty"`
	Name           string            `json:"name"`
	Regions        []Region[S, E, A] `json:"regions"`
	Events         []E               `json:"events"`
	Actions        []A               `json:"actions"`
	Complete       A                 `json:"complete"`
}

type ParallelSpec = Parallel[string, string, string]

// Table checks the region declarations and materializes their product.
func (p Parallel[S, E, A]) Table() (Table[string, string, string], error) {
	spec := ParallelSpec{ReachableLimit: p.ReachableLimit, Name: p.Name, Events: names(p.Events), Actions: names(p.Actions), Complete: string(p.Complete)}
	for _, r := range p.Regions {
		region := Region[string, string, string]{Name: r.Name, States: names(r.States), Initial: string(r.Initial), Final: string(r.Final)}
		for _, row := range r.Rows {
			region.Rows = append(region.Rows, Proposal[string, string, string]{string(row.Source), string(row.Event), string(row.Target), row.Claim, names(row.Actions)})
		}
		spec.Regions = append(spec.Regions, region)
	}
	t, err := spec.lower()
	if err != nil {
		return Table[string, string, string]{}, err
	}
	t.Parallel = &spec
	return t, nil
}

type ProductState struct {
	Parts []string
}

// Label uses byte lengths to separate variable-length local states.
func (c ProductState) Label() string {
	var b strings.Builder
	b.WriteString("multi")
	for _, s := range c.Parts {
		b.WriteString(strconv.Itoa(len(s)))
		b.WriteByte('x')
		b.WriteString(s)
	}
	return b.String()
}

// Configs returns the complete product by default. When ReachableLimit
// is positive it follows enabled events in breadth-first order.
func (p Parallel[S, E, A]) Configs() ([]ProductState, error) {
	if p.ReachableLimit == 0 {
		return p.configs(ProductState{}, nil)
	}
	initial, finals, err := p.endpoints()
	if err != nil {
		return nil, err
	}
	return p.configs(initial, finals)
}

func (p Parallel[S, E, A]) configs(initial ProductState, finals []string) ([]ProductState, error) {
	if len(p.Regions) < 2 || len(p.Regions) > 256 {
		return nil, fmt.Errorf("expected 2 to 256 regions")
	}
	if p.ReachableLimit < 0 || p.ReachableLimit > 256 {
		return nil, fmt.Errorf("reachable limit must be in [1,256] or zero for the complete product")
	}
	if p.ReachableLimit != 0 {
		return p.discover(initial, finals)
	}
	configs := []ProductState{{}}
	for _, r := range p.Regions {
		if len(r.States) == 0 || len(r.States) > 256/len(configs) {
			return nil, fmt.Errorf("expected nonempty regions with at most 256 total configurations")
		}
		var next []ProductState
		for _, c := range configs {
			for _, s := range r.States {
				next = append(next, ProductState{append(slices.Clone(c.Parts), string(s))})
			}
		}
		configs = next
	}
	return configs, nil
}

func (r Region[S, E, A]) validate(events []E, actions []A, complete A) error {
	if !slices.Contains(r.States, r.Final) {
		return fmt.Errorf("unknown final state %q", r.Final)
	}
	local := Table[S, E, A]{Name: r.Name, States: r.States, Events: events, Actions: actions, Initial: r.Initial}
	for _, v := range r.Rows {
		if v.Source == r.Final || slices.Contains(v.Actions, complete) {
			return fmt.Errorf("outgoing final transition or reserved completion action")
		}
		if v.Claim != "" {
			if _, err := inventory("claim", []string{v.Claim}); err != nil {
				return err
			}
		}
		local.Rows = append(local.Rows, Row[S, E, A]{v.Source, v.Event, v.Target, v.Actions})
	}
	_, err := local.Compile()
	return err
}

func (p Parallel[S, E, A]) lower() (Table[string, string, string], error) {
	t := Table[string, string, string]{Name: p.Name, Events: names(p.Events), Actions: names(p.Actions)}
	if !slices.Contains(p.Actions, p.Complete) {
		return t, fmt.Errorf("missing completion action")
	}
	initial, finals, err := p.endpoints()
	if err != nil {
		return t, err
	}
	configs, err := p.configs(initial, finals)
	if err != nil {
		return t, err
	}
	t.Initial = initial.Label()
	for _, s := range configs {
		t.States = append(t.States, s.Label())
		for _, e := range p.Events {
			row, _, ok := p.resolve(s, e, finals)
			if ok {
				t.Rows = append(t.Rows, row)
			}
		}
	}
	_, err = t.Compile()
	return t, err
}

func (p Parallel[S, E, A]) resolve(s ProductState, e E, finals []string) (Row[string, string, string], ProductState, bool) {
	row := Row[string, string, string]{Source: s.Label(), Event: string(e)}
	next := ProductState{slices.Clone(s.Parts)}
	used := map[string]bool{}
	handled := false
	for i, r := range p.Regions {
		for _, v := range r.Rows {
			if string(v.Source) != s.Parts[i] || v.Event != e || used[v.Claim] {
				continue
			}
			if v.Claim != "" {
				used[v.Claim] = true
			}
			handled = true
			next.Parts[i] = string(v.Target)
			row.Actions = append(row.Actions, names(v.Actions)...)
			break
		}
	}
	row.Target = next.Label()
	if handled && slices.Equal(next.Parts, finals) {
		row.Actions = append(row.Actions, string(p.Complete))
	}
	return row, next, handled
}

// discover never constructs unreachable tuples. The bound is checked before
// insertion and an incomplete enumeration cannot be used as a table.
func (p Parallel[S, E, A]) discover(initial ProductState, finals []string) ([]ProductState, error) {
	queue := []ProductState{initial}
	known := map[string]bool{initial.Label(): true}
	for i := 0; i < len(queue); i++ {
		for _, event := range p.Events {
			row, next, ok := p.resolve(queue[i], event, finals)
			if !ok || known[row.Target] {
				continue
			}
			if len(queue) >= p.ReachableLimit {
				return nil, fmt.Errorf("exceeded reachable parallel limit %d on %q", p.ReachableLimit, event)
			}
			known[row.Target] = true
			queue = append(queue, next)
		}
	}
	return queue, nil
}

func (p Parallel[S, E, A]) endpoints() (ProductState, []string, error) {
	var initial ProductState
	var finals, regions []string
	for _, r := range p.Regions {
		if err := r.validate(p.Events, p.Actions, p.Complete); err != nil {
			return initial, nil, fmt.Errorf("region %q: %w", r.Name, err)
		}
		initial.Parts = append(initial.Parts, string(r.Initial))
		finals = append(finals, string(r.Final))
		regions = append(regions, r.Name)
	}
	if _, err := inventory("region", regions); err != nil {
		return initial, nil, err
	}
	if slices.Equal(initial.Parts, finals) {
		return initial, nil, fmt.Errorf("all regions already final")
	}
	return initial, finals, nil
}
