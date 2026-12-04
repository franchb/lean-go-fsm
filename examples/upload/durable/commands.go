package durable

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

// ErrCommandReuse means that a command ID already identifies a different input for this upload.
var ErrCommandReuse = errors.New("upload command ID reused with different input")

// ApplyOnce commits an input and returns its transition version. Repeating a command ID
// with the same input returns the original version, even if expected is now stale.
// Command IDs are nonempty, scoped to one upload, and retained for its lifetime.
func (s *Store) ApplyOnce(ctx context.Context, id, commandID string, expected int64, input machine.Input) (int64, error) {
	if commandID == "" {
		return 0, errors.New("empty upload command ID")
	}
	identity, err := commandInput(input)
	if err != nil {
		return 0, err
	}
	var version int64
	err = s.queue.Transaction(ctx, func(tx *sql.Tx) error {
		var saved string
		err := tx.QueryRowContext(ctx, "SELECT input, version FROM command_receipts WHERE upload_id=? AND command_id=?", id, commandID).Scan(&saved, &version)
		switch {
		case err == nil:
			if saved != identity {
				return fmt.Errorf("%w: upload %q, command %q", ErrCommandReuse, id, commandID)
			}
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		if err := s.applyExpected(ctx, tx, id, expected, input); err != nil {
			return err
		}
		version = expected + 1
		_, err = tx.ExecContext(ctx, "INSERT INTO command_receipts(upload_id, command_id, input, version) VALUES (?, ?, ?, ?)", id, commandID, identity, version)
		return err
	})
	if err != nil {
		return 0, err
	}
	return version, nil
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
