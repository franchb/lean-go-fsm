package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrCommandReuse means a committed command ID identifies different input.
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
	if commandID == "" {
		return 0, errors.New("empty command ID")
	}
	var version int64
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		var saved string
		err := tx.QueryRowContext(ctx, "SELECT input, version FROM command_receipts WHERE upload_id=? AND command_id=?", instanceID, commandID).Scan(&saved, &version)
		switch {
		case err == nil:
			if saved != input {
				return fmt.Errorf("%w: instance %q, command %q", ErrCommandReuse, instanceID, commandID)
			}
			return nil
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		version, err = apply(tx)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO command_receipts(upload_id, command_id, input, version) VALUES (?, ?, ?, ?)", instanceID, commandID, input, version)
		return err
	})
	if err != nil {
		return 0, err
	}
	return version, nil
}
