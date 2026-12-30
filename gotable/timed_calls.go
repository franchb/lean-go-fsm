package gotable

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/franchb/lean-go-fsm/deadline"
)

// ChildTimeout identifies the timer activation inside one invocation.
// Persist and return the entire ticket, including its original owner.
type ChildTimeout struct {
	Site       string         `json:"site"`
	Invocation uint64         `json:"invocation,string"`
	Event      string         `json:"event"`
	Token      deadline.Token `json:"token"`
}

type timerSnapshot struct {
	Model      string              `json:"model"`
	Instance   string              `json:"instance"`
	State      string              `json:"state"`
	Invocation uint64              `json:"invocation,string"`
	Clocks     []deadline.Snapshot `json:"clocks"`
}

// TimedCalls serializes the state and one-shot deadlines of a flat parent
// sharing a child chart. Serialize all access and commit after each change.
type TimedCalls struct {
	machine *Machine[string, string, string]
	parents map[string]bool
	active  map[string]Activation
	tree    *Layout
	saved   timerSnapshot
}

// StartTimedCalls opens a new workflow. Use a fresh instance ID and the
// original Write document. Recover existing workflows with RestoreTimedCalls.
func StartTimedCalls(doc, instance string) (*TimedCalls, error) {
	t, err := Read(strings.NewReader(doc))
	if err != nil {
		return nil, err
	}
	if t.Calls == nil || len(t.Calls.Child.Timers) == 0 || !validLabel(instance) {
		return nil, fmt.Errorf("expected timed calls and a nonempty instance")
	}
	machine, err := t.Compile()
	if err != nil {
		return nil, err
	}
	p, err := t.Calls.Expand()
	if err != nil {
		return nil, err
	}
	a := map[string]Activation{}
	for _, v := range p.Active {
		a[v.Label] = v
	}
	parents := map[string]bool{}
	for _, state := range t.Calls.States {
		parents[state] = true
	}
	return &TimedCalls{parents: parents, machine: machine, active: a, tree: p.Tree, saved: timerSnapshot{Model: digest([]byte(doc)), Instance: instance, State: t.Initial}}, nil
}

func (m *TimedCalls) State() string { return m.saved.State }
func (m *TimedCalls) Site() string  { return m.active[m.saved.State].Site }

// Pending returns the original absolute due tick, including after restore.
func (m *TimedCalls) Pending(event string) (ChildTimeout, uint64, bool) {
	for i, c := range m.saved.Clocks {
		if m.tree.Timers[i].Timeout != event {
			continue
		}
		if token, due, ok := c.Pending(); ok {
			return ChildTimeout{m.Site(), m.saved.Invocation, event, token}, due, true
		}
	}
	return ChildTimeout{}, 0, false
}

// Dispatch handles ordinary commands only. Timeout events require Deliver.
func (m *TimedCalls) Dispatch(event string, now uint64) (Decision[string, string], error) {
	return m.saved.dispatch(m.tree, event, now, m.apply)
}

// Deliver atomically checks the ticket and applies its chart transition.
// A stale or early ticket has no effect. An error preserves both snapshots.
func (m *TimedCalls) Deliver(ticket ChildTimeout, now uint64) (Decision[string, string], error) {
	current, _, ok := m.Pending(ticket.Event)
	if !ok || current != ticket {
		return m.saved.unchanged(), nil
	}
	clocks := slices.Clone(m.saved.Clocks)
	for i, d := range m.tree.Timers {
		if d.Timeout != ticket.Event {
			continue
		}
		c, e, ok := d.Rule().Deliver(clocks[i], ticket.Token, now)
		if !ok {
			return m.saved.unchanged(), nil
		}
		clocks[i] = c
		return m.apply(e, now, clocks)
	}
	return m.saved.unchanged(), nil
}

func (s timerSnapshot) owner(site, event string) string {
	// Separate variable-length labels unambiguously and bind tokens to this model.
	b, _ := json.Marshal([]any{s.Model, s.Instance, site, s.Invocation, event})
	return string(b)
}

func (m *TimedCalls) apply(event string, now uint64, clocks []deadline.Snapshot) (Decision[string, string], error) {
	d := m.machine.Decide(m.State(), event)
	if !d.Handled {
		return d, nil
	}
	next := m.saved
	next.State = d.State
	site := m.active[d.State].Site
	if site != "" && m.Site() == "" {
		if next.Invocation == math.MaxUint64 {
			return m.saved.unchanged(), deadline.ErrExhausted
		}
		next.Invocation++
		for _, timer := range m.tree.Timers {
			clocks = append(clocks, deadline.New(next.owner(site, timer.Timeout)))
		}
	}
	if err := m.tree.applyTimers(clocks, d.Actions, now); err != nil {
		return m.saved.unchanged(), err
	}
	if site == "" {
		clocks = nil
	}
	next.Clocks = clocks
	m.saved = next
	return d, nil
}

// Mutate only a private copy until every arm has succeeded.
func (l *Layout) applyTimers(clocks []deadline.Snapshot, actions []string, now uint64) error {
	for i, c := range clocks {
		changed, err := l.Timers[i].Rule().Apply(c, actions, now)
		if err != nil {
			return err
		}
		clocks[i] = changed
	}
	return nil
}

type timedEnvelope struct {
	Version int           `json:"version"`
	Saved   timerSnapshot `json:"saved"`
	Digest  string        `json:"digest"`
}

// Checkpoint binds the active clocks and control to the declaration.
// Store the latest checkpoint in trusted storage to prevent rollback.
func (m *TimedCalls) Checkpoint() ([]byte, error) {
	return m.saved.checkpoint()
}

func (s timerSnapshot) checkpoint() ([]byte, error) {
	b, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	return json.Marshal(timedEnvelope{1, s, digest(b)})
}

func RestoreTimedCalls(doc, instance string, raw []byte) (*TimedCalls, error) {
	m, err := StartTimedCalls(doc, instance)
	if err != nil {
		return nil, err
	}
	s, err := m.saved.restore(raw)
	if err != nil || !m.validSnapshot(s) {
		return nil, ErrCheckpoint
	}
	m.saved = s
	return m, nil
}

func (expected timerSnapshot) restore(raw []byte) (timerSnapshot, error) {
	var env timedEnvelope
	if json.Unmarshal(raw, &env) != nil || env.Version != 1 || env.Saved.Model != expected.Model || env.Saved.Instance != expected.Instance {
		return timerSnapshot{}, ErrCheckpoint
	}
	s := env.Saved
	b, err := json.Marshal(s)
	if err != nil || digest(b) != env.Digest {
		return timerSnapshot{}, ErrCheckpoint
	}
	return s, nil
}

func (m *TimedCalls) validSnapshot(s timerSnapshot) bool {
	a, ok := m.active[s.State]
	if !ok {
		return len(s.Clocks) == 0 && m.parents[s.State]
	}
	return s.Invocation != 0 && m.tree.validClocks(s, a.Site, a.Leaf)
}

func (l *Layout) validClocks(s timerSnapshot, site, leaf string) bool {
	if len(s.Clocks) != len(l.Timers) {
		return false
	}
	for i, c := range s.Clocks {
		timer := l.Timers[i]
		_, _, armed := c.Pending()
		active := slices.Contains(l.Paths[leaf], timer.Owner)
		if c.Active() != active || armed != active || c.Owner() != s.owner(site, timer.Timeout) {
			return false
		}
	}
	return true
}

// Both timed adapters reserve timeout inputs. Only Deliver verifies tokens.
func (s timerSnapshot) dispatch(tree *Layout, event string, now uint64, apply func(string, uint64, []deadline.Snapshot) (Decision[string, string], error)) (Decision[string, string], error) {
	for _, timer := range tree.Timers {
		if timer.Timeout == event {
			return s.unchanged(), nil
		}
	}
	return apply(event, now, slices.Clone(s.Clocks))
}

func (s timerSnapshot) unchanged() Decision[string, string] {
	return Decision[string, string]{State: s.State}
}
