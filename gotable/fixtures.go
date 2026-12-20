package gotable

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
)

// Memory is the observable product of control and monitor summaries.
// Absolute stream positions are excluded because they do not affect dispatch.
type Memory struct {
	State    string       `json:"state"`
	Flags    []bool       `json:"flags"`
	Progress []Obligation `json:"progress"`
}

// MonitorCase starts at startup, runs Prefix, checks Before and exercises
// one event, including refusals. Observe the ordered actions before saving.
type MonitorCase struct {
	Result   string      `json:"result,omitempty"`
	Prefix   []string    `json:"prefix"`
	Before   Memory      `json:"before"`
	Expected Observation `json:"expected"`
	After    Memory      `json:"after"`
}

type MonitorSuite struct {
	Schema   string        `json:"schema"`
	Memories []Memory      `json:"-"`
	Machine  string        `json:"machine"`
	Initial  Memory        `json:"initial"`
	Cases    []MonitorCase `json:"cases"`
}

func (m *MonitorPair) Memory() Memory {
	return Memory{m.safety.saved.State, slices.Clone(m.safety.saved.Flags), m.Status()}
}

func (m Memory) key() string {
	b, _ := json.Marshal(m)
	return string(b)
}

func (m Memory) next(rules []Certificate, progress []ProgressRule, o Observation, result string) Memory {
	next := Memory{o.State, slices.Clone(m.Flags), slices.Clone(m.Progress)}
	edge := Transition{m.State, o.Event, o.State, o.Actions}
	for i, c := range rules {
		next.Flags[i], _ = advanceStep(c.Rule, m.Flags[i], edge, o.Handled, result)
	}
	if o.Handled {
		updateObligations(progress, next.Progress, o, result)
	}
	return next
}

// MonitorFixtures explores every reachable memory and every declared input.
// FixtureLimit bounds the number of memories. Exceeding it returns no suite.
func (t Table[S, E, A]) MonitorFixtures() (MonitorSuite, error) {
	var none MonitorSuite
	if t.FixtureLimit <= 0 {
		return none, fmt.Errorf("set a positive monitor fixture limit")
	}
	certs, err := t.Check()
	if err != nil {
		return none, err
	}
	if len(certs)+len(t.Progress) == 0 {
		return none, fmt.Errorf("monitor fixtures require at least one rule")
	}
	machine, err := t.Compile()
	if err != nil {
		return none, err
	}
	first := Memory{State: string(t.Initial), Flags: make([]bool, len(certs)), Progress: make([]Obligation, len(t.Progress))}
	for i, c := range certs {
		first.Flags[i], _ = advance(c.Rule, false, "", t.Startup)
	}
	for i, p := range t.Progress {
		first.Progress[i] = startObligation(p, p.Trigger == nil && !slices.Contains(p.Goals, first.State))
	}
	suite := MonitorSuite{Schema: "lean-go-fsm/monitor-fixtures/v1", Machine: t.Name, Initial: first}
	if t.Outcomes != nil {
		suite.Schema = "lean-go-fsm/monitor-fixtures/v2"
	}
	queue := []Memory{first}
	paths := map[string][]string{first.key(): {}}
	for i := 0; i < len(queue); i++ {
		m := queue[i]
		path := paths[m.key()]
		for _, e := range t.Events {
			decision := machine.Decide(S(m.State), e)
			o := Observation{string(e), decision.Handled, string(decision.State), names(decision.Actions)}
			next := m.next(certs, t.Progress, o, decision.Result)
			key := next.key()
			if _, seen := paths[key]; !seen {
				if len(queue) >= t.FixtureLimit {
					return none, fmt.Errorf("exceeded monitor fixture limit %d", t.FixtureLimit)
				}
				queue = append(queue, next)
				paths[key] = append(slices.Clone(path), string(e))
			}
			suite.Cases = append(suite.Cases, MonitorCase{Prefix: path, Before: m, Expected: o, Result: decision.Result, After: next})
		}
	}
	suite.Memories = queue
	return suite, nil
}

// WriteMonitorFixtures exports the same deterministic suite as the Lean
// contract generated from this declaration. Run Generate before publishing.
func (t Table[S, E, A]) WriteMonitorFixtures(w io.Writer) error {
	suite, err := t.MonitorFixtures()
	if err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(suite)
}

// Check runs each case against a fresh consumer. The callback returns
// observed memory after setup, the dispatch and memory after dispatch.
func (s MonitorSuite) Check(run func([]string, string) (Memory, Observation, Memory, error)) error {
	if s.Schema != "lean-go-fsm/monitor-fixtures/v1" || len(s.Cases) == 0 || run == nil {
		return fmt.Errorf("invalid monitor fixture suite")
	}
	return s.check(func(prefix []string, event string) (Memory, ObservedDecision, Memory, error) {
		before, o, after, err := run(prefix, event)
		return before, ObservedDecision{Observation: o}, after, err
	})
}

// CheckDecisions checks a v2 suite including the business reply.
// A callback error represents a transport or adapter failure.
func (s MonitorSuite) CheckDecisions(run func([]string, string) (Memory, ObservedDecision, Memory, error)) error {
	if s.Schema != "lean-go-fsm/monitor-fixtures/v2" || len(s.Cases) == 0 || run == nil {
		return fmt.Errorf("invalid decision fixture suite")
	}
	for i, c := range s.Cases {
		if c.Expected.Handled != (c.Result != "") {
			return fmt.Errorf("invalid expected result in case %d", i)
		}
	}
	return s.check(run)
}

func (s MonitorSuite) check(run func([]string, string) (Memory, ObservedDecision, Memory, error)) error {
	for i, c := range s.Cases {
		before, observed, after, err := run(slices.Clone(c.Prefix), c.Expected.Event)
		if err != nil {
			return fmt.Errorf("monitor case %d: %w", i, err)
		}
		if observed.Result != c.Result {
			return fmt.Errorf("monitor case %d on %q: %w: result %q, expected %q", i, c.Expected.Event, ErrDiverged, observed.Result, c.Result)
		}
		if !before.Equal(c.Before) || !after.Equal(c.After) || observed.Event != c.Expected.Event || observed.Handled != c.Expected.Handled || observed.State != c.Expected.State || !slices.Equal(observed.Actions, c.Expected.Actions) {
			return fmt.Errorf("monitor case %d on %q: %w", i, c.Expected.Event, ErrDiverged)
		}
	}
	return nil
}

// Equal compares control and all summary fields in declaration order.
func (m Memory) Equal(other Memory) bool {
	return m.State == other.State && slices.Equal(m.Flags, other.Flags) && slices.Equal(m.Progress, other.Progress)
}
