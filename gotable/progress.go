package gotable

import (
	"fmt"
	"slices"

	"github.com/franchb/lean-go-fsm/temporal"
)

// ProgressRule requires every maximal sequence of handled events from
// startup to reach at least one goal. A nil bound means eventual response.
type ProgressRule struct {
	Goals []string `json:"goals"`
	Bound *uint    `json:"bound,omitempty"`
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
	Rule  ProgressRule
	Ranks []Rank
	Bound uint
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
	var results []ProgressCertificate
	for i, p := range t.Progress {
		cert, err := t.progressRule(p, next)
		if err != nil {
			return nil, fmt.Errorf("progress property %d: %w", i, err)
		}
		results = append(results, cert)
	}
	return results, nil
}

func (t Table[S, E, A]) progressRule(p ProgressRule, next func(string) []temporal.Edge[string, string]) (ProgressCertificate, error) {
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
	start := string(t.Initial)
	if p.Bound != nil {
		if bad := temporal.Check(start, *p.Bound, next, func(string) bool { return true }, func(s string) bool { return goals[s] }); bad != nil {
			return ProgressCertificate{}, &ProgressError{*bad, p}
		}
	} else if bad := temporal.Eventually(start, next, func(s string) bool { return !goals[s] }, len(t.States)); bad != nil {
		return ProgressCertificate{}, &ProgressError{bad.Witness, p}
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
	result := ProgressCertificate{Rule: p, Bound: visit(start)}
	for _, s := range t.States {
		r, found := ranks[string(s)]
		if !found {
			r = Rank{State: string(s), Choice: string(t.Events[0])}
		}
		result.Ranks = append(result.Ranks, r)
	}
	return result, nil
}
