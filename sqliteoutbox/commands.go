package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrCommandPending means admitted commands must run in FIFO order before direct dispatch.
var ErrCommandPending = errors.New("command is pending durable dispatch")

// ErrCommandReuse means a pending or committed command ID identifies different input.
var ErrCommandReuse = errors.New("command ID reused with different input")

// ApplyOnce returns the committed transition version for an incoming command.
// On first submission, apply must check any expected version, save the
// workflow and enqueue its ordered effects using tx, then return the new version.
// The receipt commits with those writes. An error rolls back all three.
//
// Input is an application-defined stable encoding of the command and all its
// arguments. Leave the expected version out of the encoding. A matching retry
// returns the saved version without calling apply, even after later transitions.
// Command IDs are nonempty and scoped to an instance for its lifetime.
func (s *Queue[T]) ApplyOnce(ctx context.Context, instanceID, commandID, input string, apply func(*sql.Tx) (int64, error)) (int64, error) {
	return s.applyOnce(ctx, instanceID, commandID, input, func(tx *sql.Tx) (receiptResult, error) {
		v, err := apply(tx)
		return receiptResult{version: v, outcome: OutcomeUnknown}, err
	})
}

// ApplyOnceWithDecision also records whether the original dispatch was accepted.
// LookupCommand retrieves that decision by ID, including after a matching retry.
func (s *Queue[T]) ApplyOnceWithDecision(ctx context.Context, instanceID, commandID, input string, apply func(*sql.Tx) (CommandDecision, error)) (int64, error) {
	return s.applyOnce(ctx, instanceID, commandID, input, func(tx *sql.Tx) (receiptResult, error) {
		d, err := apply(tx)
		return d.receipt(), err
	})
}

func (s *Queue[T]) applyOnce(ctx context.Context, instanceID, commandID, input string, apply func(*sql.Tx) (receiptResult, error)) (int64, error) {
	if commandID == "" {
		return 0, errors.New("empty command ID")
	}
	var version int64
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		prior, found, err := lookupCommand(ctx, tx, instanceID, commandID)
		if err != nil {
			return err
		}
		if found {
			if prior.Input != input {
				return fmt.Errorf("%w: instance %q, command %q", ErrCommandReuse, instanceID, commandID)
			}
			if !prior.Committed {
				return ErrCommandPending
			}
			version = prior.Version
			return nil
		}
		if err := s.RequireDrained(ctx, tx, instanceID); err != nil {
			return err
		}
		result, err := apply(tx)
		if err != nil {
			return err
		}
		version = result.version
		return recordReceipt(ctx, tx, instanceID, commandID, input, result)
	})
	if err != nil {
		return 0, err
	}
	return version, nil
}

func recordReceipt(ctx context.Context, tx *sql.Tx, instanceID, commandID, input string, result receiptResult) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO command_receipts(upload_id, command_id, input, version, outcome, reason,reply) VALUES (?, ?, ?, ?, ?, ?,?)", instanceID, commandID, input, result.version, result.outcome, result.reason, result.reply)
	return err
}
