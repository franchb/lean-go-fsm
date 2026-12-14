package turn

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const TimerSchema = `
CREATE TABLE IF NOT EXISTS fsm_timer_slots (
 run TEXT NOT NULL, name TEXT NOT NULL, generation BIGINT NOT NULL,
 seq BIGINT NOT NULL CHECK(seq > 0), PRIMARY KEY(run,name), UNIQUE(run,seq));`

// ReserveDue locks the selected run and places one due generation behind
// its current backlog. A reservation has no command receipt until promoted.
func (q Queue) ReserveDue(ctx context.Context, tx *sql.Tx, now int64) (string, error) {
	const due = `t.due<=$1 AND NOT EXISTS (SELECT 1 FROM fsm_timer_slots s WHERE s.run=t.run AND s.name=t.name)`
	query := `SELECT r.id,t.name,t.generation FROM fsm_timers t JOIN fsm_runs r ON t.run=r.id WHERE ` + due + `
		ORDER BY t.due,r.id,t.name LIMIT 1`
	if q == Postgres {
		query += " FOR UPDATE OF r SKIP LOCKED"
	}
	var run, name string
	var gen int64
	if err := tx.QueryRowContext(ctx, query, now).Scan(&run, &name, &gen); err != nil {
		return "", err
	}
	seq, err := q.next(ctx, tx, run)
	if err != nil {
		return "", err
	}
	// Recheck eligibility after the PostgreSQL lock, in a fresh statement.
	err = tx.QueryRowContext(ctx, `INSERT INTO fsm_timer_slots(run,name,generation,seq)
		SELECT $1,t.name,t.generation,$2 FROM fsm_timers t WHERE t.run=$1 AND t.name=$3 AND t.generation=$4 AND t.due<=$5
		AND NOT EXISTS (SELECT 1 FROM fsm_timer_slots s WHERE s.run=t.run AND s.name=t.name) RETURNING run`, run, seq, name, gen, now).Scan(&run)
	return run, err
}

type Firing struct {
	ID, Input string
	Sequence  int64
}

// Promote admits the oldest reservation only if no earlier command remains.
// The caller applies timer cancellations before invoking this in Advance.
func (q Queue) Promote(ctx context.Context, tx *sql.Tx, run string) (Firing, error) {
	earlier := "SELECT 1 FROM command_admissions WHERE upload_id=s.run AND pending=1 AND sequence<s.seq"
	if q == Postgres {
		earlier = "SELECT 1 FROM fsm_commands WHERE run=s.run AND version IS NULL AND seq<s.seq"
	}
	var name string
	var gen int64
	var f Firing
	err := tx.QueryRowContext(ctx, `SELECT name,generation,seq FROM fsm_timer_slots s WHERE run=$1
		AND NOT EXISTS (`+earlier+`) ORDER BY seq LIMIT 1`, run).Scan(&name, &gen, &f.Sequence)
	if errors.Is(err, sql.ErrNoRows) {
		return Firing{}, nil
	}
	if err != nil {
		return Firing{}, err
	}
	if err := tx.QueryRowContext(ctx, "DELETE FROM fsm_timers WHERE run=$1 AND name=$2 AND generation=$3 RETURNING input", run, name, gen).Scan(&f.Input); err != nil {
		return Firing{}, fmt.Errorf("promote timer: %w", err)
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM fsm_timer_slots WHERE run=$1 AND name=$2", run, name); err != nil {
		return Firing{}, err
	}
	f.ID = fmt.Sprintf("@timer/%d/%s", gen, name)
	return f, q.insert(ctx, tx, run, f.ID, f.Input, f.Sequence, true)
}
