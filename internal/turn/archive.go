package turn

import (
	"context"
	"database/sql"
	"errors"
)

const ArchiveSchema = `
CREATE TABLE IF NOT EXISTS fsm_archives (
 run TEXT PRIMARY KEY NOT NULL, version BIGINT NOT NULL);`

var ErrArchived = errors.New("workflow is archived")

// RequireActive runs under the same lock as admission or snapshot replacement.
// Check prior command identities first so an exact retry can read its receipt.
func RequireActive(ctx context.Context, tx *sql.Tx, run string) error {
	var archived bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM fsm_archives WHERE run=$1)", run).Scan(&archived); err != nil {
		return err
	}
	if archived {
		return ErrArchived
	}
	return nil
}
