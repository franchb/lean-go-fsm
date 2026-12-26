package gotable

import (
	"errors"
	"fmt"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// ErrRevisionGap signals that earlier receipts must be reconciled first.
var ErrRevisionGap = errors.New("missing committed revision")

// CommitStream translates generated constructor names to declaration labels
// for a single authoritative, immutable workflow log. Use its MonitorPair
// exclusively for this stream, including across checkpoint restores.
type CommitStream struct {
	pair                    *MonitorPair
	workflow                string
	states, events, actions map[string]string
}

func receiptNames(prefix string, labels []string) map[string]string {
	m := make(map[string]string, len(labels))
	for _, label := range labels {
		m[prefix+gofactory.Constructor(label)] = label
	}
	return m
}

// Commits binds a pair to a workflow. The startup checkpoint is revision
// zero. Resume the pair with the last observed revision after a restart.
func (m *MonitorPair) Commits(workflow string) (*CommitStream, error) {
	t := m.progress.table
	if workflow == "" || t.Executor == nil {
		return nil, fmt.Errorf("expected a workflow ID and executor declaration")
	}
	module := t.Module()
	return &CommitStream{m, workflow, receiptNames(module+".State.", t.States),
		receiptNames(module+".Event.", t.Events), receiptNames(module+".Action.", t.Actions)}, nil
}

// ObserveCommit implements the generated receipt observer. Positions already
// covered by the checkpoint are redeliveries. Only a successful observation
// of the very next revision changes the checkpoint.
func (s *CommitStream) ObserveCommit(workflow, operation string, revision uint64, before, event, state, result string, actions []string) error {
	if workflow != s.workflow || operation == "" || revision == 0 {
		return fmt.Errorf("%w: invalid receipt identity", ErrDiverged)
	}
	position := s.pair.Position()
	if revision <= position {
		return nil
	}
	if revision != position+1 {
		return fmt.Errorf("%w: expected %d, got %d", ErrRevisionGap, position+1, revision)
	}
	if s.states[before] != s.pair.safety.saved.State {
		return fmt.Errorf("%w: source %q at revision %d", ErrDiverged, before, revision)
	}
	o := Observation{Event: s.events[event], Handled: true, State: s.states[state]}
	for _, a := range actions {
		o.Actions = append(o.Actions, s.actions[a])
	}
	return s.pair.ObserveDecision(ObservedDecision{Observation: o, Result: result})
}
