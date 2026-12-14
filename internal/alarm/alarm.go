// Package alarm stores one-shot workflow timers in the dispatch transaction.
package alarm

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

const Schema = `
CREATE TABLE IF NOT EXISTS fsm_timers(
 run TEXT NOT NULL REFERENCES fsm_runs(id), name TEXT NOT NULL,
 generation BIGINT NOT NULL, due BIGINT NOT NULL, input TEXT NOT NULL,
 PRIMARY KEY(run,name));
CREATE INDEX IF NOT EXISTS fsm_due ON fsm_timers(due,run,name);`

// Change sets or replaces a named timer at an absolute tick. Cancellation
// requires an empty input and zero due tick.
type Change struct {
	Name   string
	Due    int64
	Input  string
	Cancel bool
}

func Apply(ctx context.Context, tx *sql.Tx, run string, version int64, changes []Change) error {
	for _, c := range changes {
		if strings.TrimSpace(c.Name) == "" || strings.ContainsRune(c.Name, 0) || !utf8.ValidString(c.Name) || c.Due < 0 {
			return errors.New("invalid timer name or due tick")
		}
		// A preceding cancellation or replacement invalidates a reserved slot.
		if _, err := tx.ExecContext(ctx, "DELETE FROM fsm_timer_slots WHERE run=$1 AND name=$2", run, c.Name); err != nil {
			return err
		}
		if c.Cancel {
			if c.Due != 0 || c.Input != "" {
				return errors.New("unexpected timer cancellation payload")
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM fsm_timers WHERE run=$1 AND name=$2", run, c.Name); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO fsm_timers(run,name,generation,due,input) VALUES($1,$2,$3,$4,$5)
			ON CONFLICT(run,name) DO UPDATE SET generation=excluded.generation,due=excluded.due,input=excluded.input`,
			run, c.Name, version, c.Due, c.Input); err != nil {
			return err
		}
	}
	return nil
}
