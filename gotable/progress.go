package gotable

import (
	"fmt"
	"slices"

	"github.com/franchb/lean-go-fsm/temporal"
)

// ProgressRule requires every maximal sequence of handled events from
// startup (or each accepted trigger) to reach at least one goal. A nil bound means eventual response.
type ProgressRule struct {
	Result  *string  `json:"result,omitempty"`
	Trigger *string  `json:"trigger,omitempty"`
	Goals   []string `json:"goals"`
	Bound   *uint    `json:"bound,omitempty"`
}

// After starts the response obligation at each accepted trigger's target.
// A goal reached by that transition costs zero further steps.
func After[E ~string](event E, requirement ProgressRule) ProgressRule {
	trigger := string(event)
	requirement.Trigger = &trigger
	requirement.Result = nil
	return requirement
}

// Within counts accepted transitions, including silent loops.
func Within[S ~string](bound uint, goals ...S) ProgressRule {
	return ProgressRule{Goals: names(goals), Bound: &bound}
}

// Eventually imposes no user-supplied step limit and assumes no fairness.
func Eventually[S ~string](goals ...S) ProgressRule {
	return ProgressRule{Goals: names(goals)}
}

// ProgressError contains an enabled path ending at a dead end, a repeated
// state or the limit. CycleStart is -1 unless Problem is temporal.Cycle.
type ProgressError struct {
	temporal.Witness[string, string]
	Rule ProgressRule
}

func (e *ProgressError) Error() string {
	return fmt.Sprintf("progress %s before %q on events %q, states %q", e.Problem, e.Rule.Goals, e.Events, e.States)
}

type Rank struct {
	State     string
	Reachable bool
	Steps     uint
	Choice    string
}

type ProgressCertificate struct {
	Sources []string
	Prefix  []string
	Rule    ProgressRule
	Ranks   []Rank
	Bound   uint
}

type path = temporal.Witness[string, string]
type successors = func(string) []temporal.Edge[string, string]

func progressFailure(p ProgressRule, start string, size int, next successors, goals map[string]bool) *path {
	if p.Bound != nil {
		return temporal.Check(start, *p.Bound, next, func(string) bool { return true }, func(s string) bool { return goals[s] })
	}
	if bad := temporal.Eventually(start, next, func(s string) bool { return !goals[s] }, size); bad != nil {
		return &bad.Witness
	}
	return nil
}

// Prepend the accepted history, including the triggering request, so a
// witness can be replayed from startup even on a later cycle.
func (m *Machine[S, E, A]) withPrefix(es []string, bad *path) {
	var states []string
	s, _ := m.Start()
	for _, e := range es {
		states = append(states, string(s))
		s, _, _ = m.Step(s, E(e))
	}
	bad.States = append(states, bad.States...)
	bad.Events = slices.Concat(es, bad.Events)
	if bad.CycleStart >= 0 {
		bad.CycleStart += len(es)
	}
}

func (t Table[S, E, A]) progressStarts(p ProgressRule, m *Machine[S, E, A], coverage CoverageReport, next successors, goals map[string]bool) (ProgressCertificate, []string, error) {
	c := ProgressCertificate{Rule: p}
	if err := t.validateTrigger(p); err != nil {
		return c, nil, err
	}
	if p.Trigger == nil {
		start := string(t.Initial)
		if bad := progressFailure(p, start, len(t.States), next, goals); bad != nil {
			return c, nil, &ProgressError{*bad, p}
		}
		return c, []string{start}, nil
	}
	trigger := *p.Trigger
	var starts []string
	for _, s := range coverage.States {
		if !s.Reachable {
			continue
		}
		c.Sources = append(c.Sources, s.Name)
		decision := m.Decide(S(s.Name), E(trigger))
		dst, ok := decision.State, decision.Handled && p.accepts(trigger, decision.Result)
		if !ok || slices.Contains(starts, string(dst)) {
			continue
		}
		if len(starts) == 0 {
			c.Prefix = s.Events
		}
		if bad := progressFailure(p, string(dst), len(t.States), next, goals); bad != nil {
			m.withPrefix(append(slices.Clone(s.Events), trigger), bad)
			return c, nil, &ProgressError{*bad, p}
		}
		starts = append(starts, string(dst))
	}
	if len(starts) == 0 {
		return c, nil, fmt.Errorf("no reachable acceptance of %q", trigger)
	}
	return c, starts, nil
}

// ProgressCertificates records the longest remaining path at each state
// reachable before the first goal, plus one enabled event at each non-goal.
func (t Table[S, E, A]) ProgressCertificates() ([]ProgressCertificate, error) {
	m, err := t.Compile()
	if err != nil {
		return nil, err
	}
	return t.checkProgress(m)
}

func (t Table[S, E, A]) checkProgress(m *Machine[S, E, A]) ([]ProgressCertificate, error) {
	if len(t.Progress) == 0 {
		return nil, nil
	}
	next := func(s string) []temporal.Edge[string, string] {
		var edges []temporal.Edge[string, string]
		for _, e := range t.Events {
			if r, ok := m.rows[key[S, E]{S(s), e}]; ok {
				edges = append(edges, temporal.Edge[string, string]{To: string(r.Target), Event: string(e)})
			}
		}
		return edges
	}
	var coverage CoverageReport
	if slices.ContainsFunc(t.Progress, func(p ProgressRule) bool { return p.Trigger != nil }) {
		var err error
		coverage, err = t.coverage(m)
		if err != nil {
			return nil, err
		}
	}
	var results []ProgressCertificate
	for i, p := range t.Progress {
		cert, err := t.progressRule(p, m, coverage, next)
		if err != nil {
			return nil, fmt.Errorf("progress property %d: %w", i, err)
		}
		results = append(results, cert)
	}
	return results, nil
}

func (t Table[S, E, A]) progressRule(p ProgressRule, m *Machine[S, E, A], coverage CoverageReport, next successors) (ProgressCertificate, error) {
	if len(p.Goals) == 0 {
		return ProgressCertificate{}, fmt.Errorf("missing progress goal")
	}
	goals := map[string]bool{}
	for _, g := range p.Goals {
		if goals[g] || !slices.Contains(t.States, S(g)) {
			return ProgressCertificate{}, fmt.Errorf("invalid or duplicate goal %q", g)
		}
		goals[g] = true
	}
	result, starts, err := t.progressStarts(p, m, coverage, next, goals)
	if err != nil {
		return ProgressCertificate{}, err
	}
	// A successful universal check leaves an acyclic graph up to the goals.
	ranks := map[string]Rank{}
	var visit func(string) uint
	visit = func(s string) uint {
		if r, ok := ranks[s]; ok {
			return r.Steps
		}
		r := Rank{State: s, Reachable: true, Choice: string(t.Events[0])}
		if !goals[s] {
			for _, e := range next(s) {
				r.Choice = e.Event
				r.Steps = max(r.Steps, visit(e.To)+1)
			}
		}
		ranks[s] = r
		return r.Steps
	}
	for _, start := range starts {
		result.Bound = max(result.Bound, visit(start))
	}
	for _, s := range t.States {
		r, found := ranks[string(s)]
		if !found {
			r = Rank{State: string(s), Choice: string(t.Events[0])}
		}
		result.Ranks = append(result.Ranks, r)
	}
	return result, nil
}

func (t Table[S, E, A]) validateTrigger(p ProgressRule) error {
	if p.Trigger == nil && p.Result != nil {
		return fmt.Errorf("result qualifier requires an event")
	}
	if p.Trigger == nil {
		return nil
	}
	trigger := *p.Trigger
	if p.Result != nil {
		if err := t.validateOutcome(trigger, *p.Result); err != nil {
			return err
		}
	}
	if !slices.Contains(t.Events, E(trigger)) {
		return fmt.Errorf("unknown trigger %q", trigger)
	}
	return nil
}

func (p ProgressRule) accepts(event, result string) bool {
	return p.Trigger != nil && *p.Trigger == event && (p.Result == nil || *p.Result == result)
}
