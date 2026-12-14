// Package turn maintains one ordered ticket per nonempty command FIFO.
// Callers serialize changes to the same run inside the admission/commit transaction.
package turn

import (
	"context"
	"database/sql"
)

type Queue int

const (
	SQLite Queue = iota
	Postgres
)

// Append assigns a fresh sequence under the run lock and reserves a turn
// without moving an existing ticket. SQLite can also register an earlier
// synchronous receipt, which needs a sequence but no dispatch.
func (q Queue) Append(ctx context.Context, tx *sql.Tx, run, id, input string, pending bool) (int64, error) {
	var seq int64
	var row *sql.Row
	if q == Postgres {
		row = tx.QueryRowContext(ctx, `INSERT INTO fsm_commands(run,id,input,seq)
			SELECT $1,$2,$3,COALESCE(MAX(seq),0)+1 FROM fsm_commands WHERE run=$1 RETURNING seq`, run, id, input)
	} else {
		row = tx.QueryRowContext(ctx, `INSERT INTO command_admissions(upload_id,sequence,command_id,input,pending)
			SELECT ?,COALESCE(MAX(sequence),0)+1,?,?,? FROM command_admissions WHERE upload_id=?
			RETURNING sequence`, run, id, input, pending, run)
	}
	if err := row.Scan(&seq); err != nil {
		return 0, err
	}
	if pending {
		if _, err := tx.ExecContext(ctx, "INSERT INTO fsm_turns(run) VALUES($1) ON CONFLICT(run) DO NOTHING", run); err != nil {
			return 0, err
		}
	}
	return seq, nil
}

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
