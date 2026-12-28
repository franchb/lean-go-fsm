package gotable

import (
	"errors"
	"fmt"
	"slices"

	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// ErrRevisionGap signals that earlier receipts must be reconciled first.
var ErrRevisionGap = errors.New("missing committed revision")

// ErrRevisionConflict reports a redelivery that differs from the committed
// decision for this revision. It is also an ErrDiverged error.
var ErrRevisionConflict = fmt.Errorf("%w: conflicting committed revision", ErrDiverged)

// ErrUnverifiable reports unavailable evidence for a covered revision.
var ErrUnverifiable = errors.New("unverifiable committed revision")

// CommitRecord contains the fields ReportCommit sends to the monitor. Use
// qualified constructor names and preserve action order and repetitions.
type CommitRecord struct {
	Workflow, Operation          string
	Revision                     uint64
	Before, Event, State, Result string
	Actions                      []string
}

// CommitLookup returns the authoritative decision at (workflow, revision).
// Return nil for expired or missing evidence. A storage error is preserved
// alongside ErrUnverifiable. Serialize lookups with observations.
type CommitLookup func(workflow string, revision uint64) (*CommitRecord, error)

// CommitStream translates generated constructor names to declaration labels
// for a single authoritative, immutable workflow log. Use its MonitorPair
// exclusively for this stream, including across checkpoint restores.
type CommitStream struct {
	pair                    *MonitorPair
	workflow                string
	states, events, actions map[string]string
	lookup                  CommitLookup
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
	return &CommitStream{
		pair: m, workflow: workflow,
		states:  receiptNames(module+".State.", t.States),
		events:  receiptNames(module+".Event.", t.Events),
		actions: receiptNames(module+".Action.", t.Actions),
	}, nil
}

// StrictCommits checks every redelivery against lookup, including after
// restore. New revisions use the same ordered dispatch checks as Commits.
// The checkpoint stores no receipts. Rebind the lookup after each restore.
func (m *MonitorPair) StrictCommits(workflow string, lookup CommitLookup) (*CommitStream, error) {
	if lookup == nil {
		return nil, fmt.Errorf("%w: missing commit lookup", ErrUnverifiable)
	}
	stream, err := m.Commits(workflow)
	if err != nil {
		return nil, err
	}
	stream.lookup = lookup
	return stream, nil
}

func (s *CommitStream) verifyRedelivery(r CommitRecord) error {
	old, err := s.lookup(r.Workflow, r.Revision)
	if err != nil {
		return fmt.Errorf("%w %d: %w", ErrUnverifiable, r.Revision, err)
	}
	if old == nil {
		return fmt.Errorf("%w %d", ErrUnverifiable, r.Revision)
	}
	var field string
	switch {
	case old.Workflow != r.Workflow:
		field = "workflow"
	case old.Revision != r.Revision:
		field = "revision"
	case old.Operation != r.Operation:
		field = "operation"
	case old.Before != r.Before:
		field = "source"
	case old.Event != r.Event:
		field = "event"
	case old.State != r.State:
		field = "target"
	case old.Result != r.Result:
		field = "result"
	case !slices.Equal(old.Actions, r.Actions):
		field = "actions"
	default:
		return nil
	}
	return fmt.Errorf("%w %d: %s differs", ErrRevisionConflict, r.Revision, field)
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
		if s.lookup != nil {
			return s.verifyRedelivery(CommitRecord{
				Workflow: workflow, Operation: operation, Revision: revision,
				Before: before, Event: event, State: state, Result: result, Actions: actions,
			})
		}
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
