package durable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// ErrCommandReuse means that a command ID already identifies a different input for this upload.
var ErrCommandReuse = sqliteoutbox.ErrCommandReuse

// ApplyOnce commits an input and returns its transition version. Repeating a command ID
// with the same input returns the original version, even if expected is now stale.
// Command IDs are nonempty, scoped to one upload, and retained for its lifetime.
func (s *Store) ApplyOnce(ctx context.Context, id, commandID string, expected int64, input machine.Input) (int64, error) {
	identity, err := commandInput(input)
	if err != nil {
		return 0, err
	}
	return s.queue.ApplyOnceWithDecision(ctx, id, commandID, identity, func(tx *sql.Tx) (sqliteoutbox.CommandDecision, error) {
		return s.applyExpected(ctx, tx, id, expected, input)
	})
}

// LookupCommand retrieves the original decision without rerunning the current guards.
func (s *Store) LookupCommand(ctx context.Context, id, commandID string) (sqliteoutbox.Admission, bool, error) {
	return s.queue.LookupCommand(ctx, id, commandID)
}

// Persist public codes independently of generated names and tag numbers.
func reasonCode(r machine.RejectionReason) (string, error) {
	switch r {
	case machine.RejectionReasonNone():
		return "", nil
	case machine.RejectionReasonUnavailable():
		return "unavailable", nil
	case machine.RejectionReasonNonfreshSent():
		return "nonfresh-sent", nil
	case machine.RejectionReasonNonfreshResume():
		return "nonfresh-resume", nil
	case machine.RejectionReasonWrongPart():
		return "wrong-part", nil
	case machine.RejectionReasonStaleAck():
		return "stale-ack", nil
	case machine.RejectionReasonFutureAck():
		return "future-ack", nil
	case machine.RejectionReasonWrongTimeout():
		return "wrong-timeout", nil
	default:
		return "", errors.New("unknown upload rejection reason")
	}
}

// These stored names and unsigned decimal arguments are independent of generated constructor tags.
func commandInput(input machine.Input) (string, error) {
	if part, ok := input.AsBegin(); ok {
		return fmt.Sprintf("Begin %d", part), nil
	}
	if attempt, ok := input.AsSent(); ok {
		return fmt.Sprintf("Sent %d", attempt), nil
	}
	if part, attempt, ok := input.AsAck(); ok {
		return fmt.Sprintf("Ack %d %d", part, attempt), nil
	}
	if attempt, ok := input.AsTimeout(); ok {
		return fmt.Sprintf("Timeout %d", attempt), nil
	}
	if input.IsPause() {
		return "Pause", nil
	}
	if attempt, ok := input.AsResume(); ok {
		return fmt.Sprintf("Resume %d", attempt), nil
	}
	if input.IsCancel() {
		return "Cancel", nil
	}
	return "", errors.New("unknown upload command input")
}
