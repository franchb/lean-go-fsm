package turn

import (
	"context"
	"database/sql"
)

// Existing heads receive one initial ticket. Reopening a store never resets
// a live run's position. In SQLite preserve historical arrival order.
const SQLiteEffects = `
CREATE TABLE IF NOT EXISTS fsm_effect_turns(
 ticket INTEGER PRIMARY KEY AUTOINCREMENT, run TEXT UNIQUE NOT NULL);
INSERT INTO fsm_effect_turns(run)
 SELECT upload_id FROM outbox o
 WHERE NOT EXISTS (SELECT 1 FROM fsm_effect_turns t WHERE t.run=o.upload_id)
 GROUP BY upload_id ORDER BY MIN(o.rowid);`

const PostgresEffects = `
CREATE TABLE IF NOT EXISTS fsm_effect_turns(
 ticket bigserial PRIMARY KEY, run TEXT UNIQUE NOT NULL REFERENCES fsm_runs(id));
INSERT INTO fsm_effect_turns(run)
 SELECT DISTINCT run FROM fsm_effects e
 WHERE NOT EXISTS (SELECT 1 FROM fsm_effect_turns t WHERE t.run=e.run)
 ORDER BY run ON CONFLICT(run) DO NOTHING;`

// EnqueueEffects joins the tail once per run, regardless of batch size.
func EnqueueEffects(ctx context.Context, tx *sql.Tx, run string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO fsm_effect_turns(run) VALUES($1) ON CONFLICT(run) DO NOTHING", run)
	return err
}

// DrainEffects retires the ticket only after the last acknowledgement.
// Callers hold the same writer lock as effect enqueue.
func (q Queue) DrainEffects(ctx context.Context, tx *sql.Tx, run string) error {
	pending := "SELECT 1 FROM outbox WHERE upload_id=$1"
	if q == Postgres {
		pending = "SELECT 1 FROM fsm_effects WHERE run=$1"
	}
	_, err := tx.ExecContext(ctx, "DELETE FROM fsm_effect_turns WHERE run=$1 AND NOT EXISTS ("+pending+")", run)
	return err
}
