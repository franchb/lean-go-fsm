package workflow

import (
	"context"
	"database/sql"
	"errors"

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
	Owner           string
}

// ListTimers returns a run's active timers in due order.
func ListTimers(ctx context.Context, store Store, run string) ([]Timer, error) {
	db, _, err := database(store)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT name,generation,due,input,COALESCE(owner,'') FROM fsm_timers
		LEFT JOIN fsm_timer_owners USING(run,name) WHERE run=$1 ORDER BY due,name`, run)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Timer
	for rows.Next() {
		var t Timer
		if err := rows.Scan(&t.Name, &t.Generation, &t.Due, &t.Input, &t.Owner); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// FireDue reserves the next FIFO position for one due timer. It returns a
// pending receipt and true on immediate admission. With earlier work it
// returns false and the last earlier commit promotes a still-current timer.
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
	run, err := queue.ReserveDue(ctx, tx, now)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, err
	}
	f, err := queue.Promote(ctx, tx, run)
	if err != nil {
		return Receipt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, false, err
	}
	if f.Sequence == 0 {
		return Receipt{}, false, nil
	}
	return Receipt{Run: run, ID: f.ID, Sequence: f.Sequence, Input: f.Input}, true, nil
}
