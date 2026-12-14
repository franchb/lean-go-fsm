// Package turn maintains one ordered ticket per nonempty command FIFO.
// Callers serialize changes to the same run inside the admission/commit transaction.
package turn

import (
	"context"
	"database/sql"
)

// Admit never moves an existing ticket, even for a busy run.
func Admit(ctx context.Context, tx *sql.Tx, run string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO fsm_turns(run) VALUES($1) ON CONFLICT(run) DO NOTHING", run)
	return err
}

type Queue int

const (
	SQLite Queue = iota
	Postgres
)

// Advance retires a served ticket and sends any remaining work to the tail.
func (q Queue) Advance(ctx context.Context, tx *sql.Tx, run string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM fsm_turns WHERE run=$1", run); err != nil {
		return err
	}
	const appendPending = "INSERT INTO fsm_turns(run) SELECT $1 WHERE EXISTS "
	pending := "(SELECT 1 FROM command_admissions WHERE upload_id=$1 AND pending=1)"
	if q == Postgres {
		pending = "(SELECT 1 FROM fsm_commands WHERE run=$1 AND version IS NULL)"
	}
	_, err := tx.ExecContext(ctx, appendPending+pending, run)
	return err
}
