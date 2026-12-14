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
	if err := RequireActive(ctx, tx, run); err != nil {
		return 0, err
	}
	seq, err := q.next(ctx, tx, run)
	if err != nil {
		return 0, err
	}
	return seq, q.insert(ctx, tx, run, id, input, seq, pending)
}

// The caller holds the run lock, including while choosing a reserved slot.
func (q Queue) next(ctx context.Context, tx *sql.Tx, run string) (int64, error) {
	tail := "SELECT MAX(sequence) AS n FROM command_admissions WHERE upload_id=$1"
	if q == Postgres {
		tail = "SELECT MAX(seq) AS n FROM fsm_commands WHERE run=$1"
	}
	var seq int64
	err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(n),0)+1 FROM ("+tail+
		" UNION ALL SELECT MAX(seq) FROM fsm_timer_slots WHERE run=$1) AS tails", run).Scan(&seq)
	return seq, err
}

func (q Queue) insert(ctx context.Context, tx *sql.Tx, run, id, input string, seq int64, pending bool) error {
	var err error
	if q == Postgres {
		_, err = tx.ExecContext(ctx, "INSERT INTO fsm_commands(run,id,input,seq) VALUES($1,$2,$3,$4)", run, id, input, seq)
	} else {
		_, err = tx.ExecContext(ctx, "INSERT INTO command_admissions(upload_id,sequence,command_id,input,pending) VALUES(?,?,?,?,?)", run, seq, id, input, pending)
	}
	if err != nil || !pending {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO fsm_turns(run) VALUES($1) ON CONFLICT(run) DO NOTHING", run)
	return err
}

// Advance retires a served ticket and sends any remaining work to the tail.
func (q Queue) Advance(ctx context.Context, tx *sql.Tx, run string) error {
	if _, err := q.Promote(ctx, tx, run); err != nil {
		return err
	}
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
