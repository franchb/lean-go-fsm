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
CREATE INDEX IF NOT EXISTS fsm_due ON fsm_timers(due,run,name);
CREATE TABLE IF NOT EXISTS fsm_timer_owners(
 run TEXT NOT NULL, name TEXT NOT NULL, owner TEXT NOT NULL,
 PRIMARY KEY(run,name), FOREIGN KEY(run,name) REFERENCES fsm_timers(run,name) ON DELETE CASCADE);`

// Change sets or replaces a named timer at an absolute tick. Cancellation
// requires an empty input and zero due tick.
type Change struct {
	Name   string
	Due    int64
	Input  string
	Cancel bool
	Owner  string // Optional activation key, scoped to the run.
}

func validKey(s string) bool {
	return strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0) && utf8.ValidString(s)
}

func remove(ctx context.Context, tx *sql.Tx, run, name string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM fsm_timer_slots WHERE run=$1 AND name=$2", run, name); err != nil {
		return err
	}
	// The timer's ownership row cascades on delete.
	_, err := tx.ExecContext(ctx, "DELETE FROM fsm_timers WHERE run=$1 AND name=$2", run, name)
	return err
}

func retire(ctx context.Context, tx *sql.Tx, run string, active map[string]bool) error {
	rows, err := tx.QueryContext(ctx, "SELECT name,owner FROM fsm_timer_owners WHERE run=$1", run)
	if err != nil {
		return err
	}
	defer rows.Close()
	var retired []string
	for rows.Next() {
		var name, owner string
		if err := rows.Scan(&name, &owner); err != nil {
			return err
		}
		if active == nil {
			return errors.New("missing active timer owners")
		}
		if !active[owner] {
			retired = append(retired, name)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, name := range retired {
		if err := remove(ctx, tx, run, name); err != nil {
			return err
		}
	}
	return nil
}

func applyChange(ctx context.Context, tx *sql.Tx, run string, version int64, c Change, active map[string]bool) error {
	if !validKey(c.Name) || c.Due < 0 {
		return errors.New("invalid timer name or due tick")
	}
	if c.Cancel && (c.Due != 0 || c.Input != "" || c.Owner != "") {
		return errors.New("unexpected timer cancellation payload")
	}
	if c.Owner != "" && !active[c.Owner] {
		return errors.New("inactive timer owner")
	}
	if err := remove(ctx, tx, run, c.Name); err != nil {
		return err
	}
	if c.Cancel {
		return nil
	}
	_, err := tx.ExecContext(ctx, "INSERT INTO fsm_timers(run,name,generation,due,input) VALUES($1,$2,$3,$4,$5)", run, c.Name, version, c.Due, c.Input)
	if err == nil && c.Owner != "" {
		_, err = tx.ExecContext(ctx, "INSERT INTO fsm_timer_owners(run,name,owner) VALUES($1,$2,$3)", run, c.Name, c.Owner)
	}
	return err
}

// Apply retires exited visits before arm changes or promotion of a due slot.
// A nil list cannot silently retain or clear a previously owned timer.
func Apply(ctx context.Context, tx *sql.Tx, run string, version int64, changes []Change, owners []string) error {
	var active map[string]bool
	if owners != nil {
		active = make(map[string]bool, len(owners))
		for _, id := range owners {
			if !validKey(id) || active[id] {
				return errors.New("invalid or duplicate timer owner")
			}
			active[id] = true
		}
	}
	if err := retire(ctx, tx, run, active); err != nil {
		return err
	}
	for _, c := range changes {
		if err := applyChange(ctx, tx, run, version, c, active); err != nil {
			return err
		}
	}
	return nil
}
