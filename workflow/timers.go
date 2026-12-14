package workflow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/franchb/lean-go-fsm/internal/turn"
	pg "github.com/franchb/lean-go-fsm/pgworkflow"
)

// TimerChange arms or replaces a named timer with an absolute nonnegative
// due tick and a complete wire input. Set only Name and Cancel to remove it.
type TimerChange = pg.TimerChange

func database(store Store) (*sql.DB, turn.Queue, error) {
	switch s := store.(type) {
	case sqlite:
		return s.queue.DB(), turn.SQLite, nil
	case postgres:
		return s.DB, turn.Postgres, nil
	default:
		return nil, 0, errors.New("operation requires a built-in workflow store")
	}
}

// Timer is an active one-shot slot. Generation is the version that armed it.
type Timer struct {
	Name            string
	Generation, Due int64
	Input           string
}

// ListTimers returns a run's active timers in due order.
func ListTimers(ctx context.Context, store Store, run string) ([]Timer, error) {
	db, _, err := database(store)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, "SELECT name,generation,due,input FROM fsm_timers WHERE run=$1 ORDER BY due,name", run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Timer
	for rows.Next() {
		var t Timer
		if err := rows.Scan(&t.Name, &t.Generation, &t.Due, &t.Input); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// FireDue atomically moves one due timer on an idle run into the ordinary
// command FIFO. The result is a pending receipt, not a dispatch decision.
// Use the same persistent clock as the handler. Reserve the @timer/ ID prefix.
func FireDue(ctx context.Context, store Store, now int64) (Receipt, bool, error) {
	if now < 0 {
		return Receipt{}, false, errors.New("negative timer tick")
	}
	db, queue, err := database(store)
	if err != nil {
		return Receipt{}, false, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, false, err
	}
	defer tx.Rollback()
	r, err := takeTimer(ctx, tx, queue, now)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, err
	}
	r.Sequence, err = queue.Append(ctx, tx, r.Run, r.ID, r.Input, true)
	if err != nil {
		return Receipt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, false, err
	}
	return r, true, nil
}

func takeTimer(ctx context.Context, tx *sql.Tx, q turn.Queue, now int64) (Receipt, error) {
	query := `SELECT r.id,t.name,t.generation FROM fsm_timers t JOIN fsm_runs r ON t.run=r.id
		WHERE t.due<=$1 AND NOT EXISTS (SELECT 1 FROM fsm_turns WHERE run=r.id)
		ORDER BY t.due,r.id,t.name LIMIT 1`
	if q == turn.Postgres {
		query += " FOR UPDATE OF r SKIP LOCKED"
	}
	var run, name, input string
	var generation int64
	if err := tx.QueryRowContext(ctx, query, now).Scan(&run, &name, &generation); err != nil {
		return Receipt{}, err
	}
	// A competing PostgreSQL transaction can commit between the selection
	// snapshot and the row lock. Recheck both the slot and run under the lock.
	err := tx.QueryRowContext(ctx, `DELETE FROM fsm_timers
		WHERE run=$1 AND name=$2 AND generation=$3 AND due<=$4
		AND NOT EXISTS (SELECT 1 FROM fsm_turns WHERE run=$1) RETURNING input`, run, name, generation, now).Scan(&input)
	if err != nil {
		return Receipt{}, err
	}
	return Receipt{Run: run, ID: fmt.Sprintf("@timer/%d/%s", generation, name), Input: input}, nil
}
