package gotable

import (
	"errors"
	"fmt"
	"slices"
	"unicode/utf8"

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
	if workflow == "" || !utf8.ValidString(workflow) || t.Executor == nil {
		return nil, fmt.Errorf("expected a workflow ID and executor declaration")
	}
	if m.workflow != "" && m.workflow != workflow {
		return nil, fmt.Errorf("%w: workflow mismatch", ErrCheckpoint)
	}
	m.workflow = workflow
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

func (s *CommitStream) readRevision(revision uint64) (*CommitRecord, error) {
	r, err := s.lookup(s.workflow, revision)
	if err != nil {
		return nil, fmt.Errorf("%w %d: %w", ErrUnverifiable, revision, err)
	}
	if r == nil {
		return nil, fmt.Errorf("%w %d", ErrUnverifiable, revision)
	}
	if r.Workflow != s.workflow {
		return nil, fmt.Errorf("%w %d: workflow differs", ErrRevisionConflict, revision)
	}
	if r.Revision != revision {
		return nil, fmt.Errorf("%w %d: revision differs", ErrRevisionConflict, revision)
	}
	return r, nil
}

func (s *CommitStream) verifyRedelivery(r CommitRecord) error {
	old, err := s.readRevision(r.Revision)
	if err != nil {
		return err
	}
	var field string
	switch {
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

// Position is the last successfully observed committed revision.
func (s *CommitStream) Position() uint64 { return s.pair.Position() }

// Memory returns the control state, safety flags and remaining progress budgets.
func (s *CommitStream) Memory() Memory { return s.pair.Memory() }

// Checkpoint binds the paired summaries and position to this workflow.
// Persist the latest checkpoint and its position together in trusted storage.
func (s *CommitStream) Checkpoint() ([]byte, error) { return s.pair.Checkpoint() }

// RestoreCommitStream resumes a workflow-bound checkpoint with a fresh
// authoritative lookup. Legacy unbound checkpoints carry no workflow evidence.
func RestoreCommitStream(doc, workflow string, raw []byte, position uint64, lookup CommitLookup) (*CommitStream, error) {
	pair, err := RestoreMonitorPair(doc, raw, position)
	if err != nil {
		return nil, err
	}
	if pair.workflow == "" || pair.workflow != workflow {
		return nil, fmt.Errorf("%w: missing or different workflow", ErrCheckpoint)
	}
	return pair.StrictCommits(workflow, lookup)
}

// CatchUp reads at most limit authoritative decisions through the inclusive
// target revision. Bind a lookup with StrictCommits first. On any error the
// stream retains the verified prefix and returns its position. Checkpoint
// between pages or retry from that position after the error is resolved.
func (s *CommitStream) CatchUp(through uint64, limit int) (uint64, error) {
	if s.lookup == nil {
		return s.Position(), fmt.Errorf("%w: missing commit lookup", ErrUnverifiable)
	}
	if limit <= 0 {
		return s.Position(), fmt.Errorf("expected a positive catch-up limit")
	}
	for s.Position() < through && limit > 0 {
		rev := s.Position() + 1
		r, err := s.readRevision(rev)
		if err != nil {
			return s.Position(), err
		}
		if err := s.ObserveCommit(r.Workflow, r.Operation, r.Revision, r.Before, r.Event, r.State, r.Result, r.Actions); err != nil {
			return s.Position(), fmt.Errorf("revision %d: %w", rev, err)
		}
		limit--
	}
	return s.Position(), nil
}
