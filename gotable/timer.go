package gotable

import (
	"fmt"
	"slices"

	"github.com/franchb/lean-go-fsm/deadline"
)

// Timer declares one state-owned timeout. Reserve Arm and Cancel in the
// chart's action alphabet and Timeout in its event alphabet. For a
// GuardedChart, Timeout names an input kind before flattening and the
// corresponding concrete tuple label in Layout.Timers.
type Timer[S, E, A ~string] struct {
	Owner   S      `json:"owner"`
	Target  S      `json:"target"`
	Arm     A      `json:"arm"`
	Cancel  A      `json:"cancel"`
	Timeout E      `json:"timeout"`
	Delay   uint64 `json:"delay"`
}

// Rule connects the declared labels to the one-shot deadline runtime.
func (d Timer[S, E, A]) Rule() deadline.Rule[A, E] {
	return deadline.Rule[A, E]{Arm: d.Arm, Cancel: d.Cancel, Timeout: d.Timeout, Delay: d.Delay}
}

type TimerSpec = Timer[string, string, string]

func (d Timer[S, E, A]) spec() TimerSpec {
	return TimerSpec{Owner: string(d.Owner), Target: string(d.Target), Arm: string(d.Arm), Cancel: string(d.Cancel), Timeout: string(d.Timeout), Delay: d.Delay}
}

func (l *Layout) addTimer(d TimerSpec) error {
	owner := slices.IndexFunc(l.Nodes, func(n Node[string, string]) bool { return n.ID == d.Owner })
	if owner < 0 {
		return fmt.Errorf("unknown timer owner %q", d.Owner)
	}
	n := &l.Nodes[owner]
	n.Entry = append(n.Entry, d.Arm)
	n.Exit = append(n.Exit, d.Cancel)
	if g := l.Guards; g != nil {
		input, err := g.timerInput(d.Timeout)
		if err != nil {
			return err
		}
		when := make([]Compare, len(g.Fields))
		for i := range when {
			when[i] = Any
		}
		g.Rules = append(g.Rules, guardRule{TupleRule: TupleRule[string, string, string, uint64]{
			Source: d.Owner, Target: d.Target, Event: d.Timeout, When: when,
		}})
		d.Timeout = input.Label()
	} else {
		l.Handlers = append(l.Handlers, Handler[string, string, string]{Source: d.Owner, Target: d.Target, Event: d.Timeout})
	}
	l.Timers = append(l.Timers, d)
	return nil
}

// Validate reserved labels after expansion and again when reading JSON.
func (l *Layout) checkTimers() error {
	actions, events := map[string]bool{}, map[string]bool{}
	for _, d := range l.Timers {
		if d.Arm == d.Cancel || actions[d.Arm] || actions[d.Cancel] || events[d.Timeout] {
			return fmt.Errorf("duplicate timer marker or timeout for %q", d.Owner)
		}
		actions[d.Arm], actions[d.Cancel], events[d.Timeout] = true, true, true
		if err := l.checkTimer(d); err != nil {
			return err
		}
	}
	return nil
}

func (l *Layout) checkTimer(d TimerSpec) error {
	marker := func(a string) bool { return a == d.Arm || a == d.Cancel }
	if err := l.checkLifecycleMarkers(d, marker); err != nil {
		return err
	}
	if l.Guards != nil {
		return l.Guards.checkTimer(d, marker)
	}
	count := 0
	for _, h := range l.Handlers {
		if slices.ContainsFunc(h.Actions, marker) {
			return fmt.Errorf("timer markers reserved for entry and exit")
		}
		if h.Event == d.Timeout {
			if h.Source != d.Owner || h.Target != d.Target || h.Stay || h.Resume || h.Internal || len(h.Actions) != 0 {
				return fmt.Errorf("reserved timeout %q", d.Timeout)
			}
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("missing timer owner or handler for %q", d.Timeout)
	}
	return nil
}

func (l *Layout) checkLifecycleMarkers(d TimerSpec, marker func(string) bool) error {
	found := false
	for _, n := range l.Nodes {
		if n.ID == d.Owner {
			found = true
		}
		if !validMarker(n.Entry, marker, d.Arm, n.ID == d.Owner) || !validMarker(n.Exit, marker, d.Cancel, n.ID == d.Owner) {
			return fmt.Errorf("invalid lifecycle markers for timer %q", d.Timeout)
		}
	}
	for _, rules := range [][]Automatic[string, string]{l.Done, l.Always} {
		for _, h := range rules {
			if slices.ContainsFunc(h.Actions, marker) {
				return fmt.Errorf("timer markers reserved for entry and exit")
			}
		}
	}
	if !found {
		return fmt.Errorf("missing timer owner or handler for %q", d.Timeout)
	}
	return nil
}

func (g *GuardLayout) timerInput(kind string) (Tuple[string, uint64], error) {
	var input Tuple[string, uint64]
	count := 0
	for _, e := range g.Inputs {
		if e.Kind == kind {
			input = e
			count++
		}
	}
	if count != 1 {
		return input, fmt.Errorf("timer %q requires exactly one input tuple", kind)
	}
	return input, nil
}

// Validate the whole declared alphabet, including unreachable owners,
// guards shadowed by child handlers, and unused input variants.
func (g *GuardLayout) checkTimer(d TimerSpec, marker func(string) bool) error {
	i := slices.IndexFunc(g.Inputs, func(e Tuple[string, uint64]) bool { return e.Label() == d.Timeout })
	if i < 0 {
		return fmt.Errorf("unknown timeout %q", d.Timeout)
	}
	input, err := g.timerInput(g.Inputs[i].Kind)
	if err != nil {
		return err
	}
	count := 0
	for _, h := range g.Rules {
		if slices.ContainsFunc(h.Actions, marker) {
			return fmt.Errorf("timer markers reserved for entry and exit")
		}
		if h.Event == input.Kind {
			if h.Source != d.Owner || h.Target != d.Target || h.Stay || h.Resume || h.Internal || h.Refuse ||
				len(h.Actions)+len(h.Set) != 0 || len(h.When) != len(g.Fields) ||
				slices.ContainsFunc(h.When, func(c Compare) bool { return c != Any }) {
				return fmt.Errorf("reserved timeout %q", d.Timeout)
			}
			count++
		}
	}
	if count != 1 {
		return fmt.Errorf("expected one handler for timeout %q", d.Timeout)
	}
	return nil
}

func validMarker(as []string, marker func(string) bool, want string, owner bool) bool {
	for _, a := range as {
		if !marker(a) {
			continue
		}
		if !owner || a != want {
			return false
		}
		owner = false
	}
	return !owner
}

// Timer markers and timeout inputs belong exclusively to the child.
// Validate declarations again on import, including all parent routes.
func (c *CallSpec) validateTimers() error {
	if err := c.Child.checkTimers(); err != nil {
		return err
	}
	for _, timer := range c.Child.Timers {
		if c.Exits[timer.Owner] != "" {
			return fmt.Errorf("terminal leaf cannot own timer %q", timer.Timeout)
		}
		conflict := func(actions []string) bool {
			return slices.Contains(actions, timer.Arm) || slices.Contains(actions, timer.Cancel)
		}
		for _, r := range c.Rows {
			if r.Event == timer.Timeout || conflict(r.Actions) {
				return fmt.Errorf("parent uses reserved timer %q", timer.Timeout)
			}
		}
		for _, site := range c.Calls {
			if site.Event == timer.Timeout || conflict(site.Actions) || conflict(site.OwnerEntry) || conflict(site.OwnerExit) {
				return fmt.Errorf("site uses reserved timer %q", timer.Timeout)
			}
			for _, route := range site.Returns {
				if conflict(route.Actions) {
					return fmt.Errorf("return emits timer marker")
				}
			}
			for e, route := range site.Fallback {
				if e == timer.Timeout || conflict(route.Actions) {
					return fmt.Errorf("fallback uses reserved timer %q", timer.Timeout)
				}
			}
		}
	}
	return nil
}
