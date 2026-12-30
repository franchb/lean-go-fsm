package gotable

import (
	"fmt"
	"slices"
	"strings"

	"github.com/franchb/lean-go-fsm/deadline"
)

// TimedChart pairs one chart configuration with all of its one-shot clocks.
// Serialize calls. Commit a checkpoint and application changes together before
// scheduling any callbacks; use the same persistent tick source after restart.
type TimedChart struct {
	machine *Machine[string, string, string]
	tree    *Layout
	saved   timerSnapshot
}

func loadTimedChart(doc, instance string) (*TimedChart, error) {
	t, err := Read(strings.NewReader(doc))
	if err != nil {
		return nil, err
	}
	if t.Hierarchy == nil || len(t.Hierarchy.Timers) == 0 || !validLabel(instance) {
		return nil, fmt.Errorf("expected a timed chart and a nonempty instance")
	}
	machine, err := t.Compile()
	if err != nil {
		return nil, err
	}
	return &TimedChart{machine: machine, tree: t.Hierarchy, saved: timerSnapshot{
		Model: digest([]byte(doc)), Instance: instance, State: t.Initial,
	}}, nil
}

// StartTimedChart opens a fresh Chart or GuardedChart from its Write document.
// Use a unique instance ID. The returned startup actions have already been
// applied to the clocks. RestoreTimedChart never repeats them.
func StartTimedChart(doc, instance string, now uint64) (*TimedChart, []string, error) {
	m, err := loadTimedChart(doc, instance)
	if err != nil {
		return nil, nil, err
	}
	_, actions := m.machine.Start()
	for _, t := range m.tree.Timers {
		m.saved.Clocks = append(m.saved.Clocks, deadline.New(m.saved.owner("", t.Timeout)))
	}
	if err := m.tree.applyTimers(m.saved.Clocks, actions, now); err != nil {
		return nil, nil, err
	}
	return m, actions, nil
}

// State includes saved data and history in the flattened configuration label.
func (m *TimedChart) State() string { return m.saved.State }

// Pending takes a concrete timeout event label, including the tuple suffix on a
// guarded chart. The token binds the model, workflow, timer and activation.
func (m *TimedChart) Pending(event string) (deadline.Token, uint64, bool) {
	for i, t := range m.tree.Timers {
		if t.Timeout == event {
			return m.saved.Clocks[i].Pending()
		}
	}
	return deadline.Token{}, 0, false
}

// Dispatch accepts ordinary concrete event labels. A reserved timeout can
// only be dispatched by Deliver, even when its owner is currently active.
func (m *TimedChart) Dispatch(event string, now uint64) (Decision[string, string], error) {
	return m.saved.dispatch(m.tree, event, now, m.apply)
}

// Deliver consumes a due token and dispatches its timeout as one change.
// A refused callback or error preserves the state and every clock.
func (m *TimedChart) Deliver(token deadline.Token, now uint64) (Decision[string, string], error) {
	for i, t := range m.tree.Timers {
		clock, event, fired := t.Rule().Deliver(m.saved.Clocks[i], token, now)
		if fired {
			clocks := slices.Clone(m.saved.Clocks)
			clocks[i] = clock
			return m.apply(event, now, clocks)
		}
	}
	return m.saved.unchanged(), nil
}

func (m *TimedChart) apply(event string, now uint64, clocks []deadline.Snapshot) (Decision[string, string], error) {
	d := m.machine.Decide(m.State(), event)
	if !d.Handled {
		return d, nil
	}
	if err := m.tree.applyTimers(clocks, d.Actions, now); err != nil {
		return m.saved.unchanged(), err
	}
	m.saved.State, m.saved.Clocks = d.State, clocks
	return d, nil
}

// Checkpoint retains inactive clocks too, so re-entry cannot reuse a token.
func (m *TimedChart) Checkpoint() ([]byte, error) { return m.saved.checkpoint() }

// RestoreTimedChart resumes the latest trusted checkpoint for this document
// and workflow. A checksum detects accidental corruption, not rollback.
func RestoreTimedChart(doc, instance string, raw []byte) (*TimedChart, error) {
	m, err := loadTimedChart(doc, instance)
	if err != nil {
		return nil, err
	}
	s, err := m.saved.restore(raw)
	if err != nil || s.Invocation != 0 {
		return nil, ErrCheckpoint
	}
	for _, c := range m.tree.Configs {
		if c.Label == s.State && m.tree.validClocks(s, "", c.Leaf) {
			m.saved = s
			return m, nil
		}
	}
	return nil, ErrCheckpoint
}
