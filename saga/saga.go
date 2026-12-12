// Package saga records compensations for confirmed steps in SQLite. Use an
// immediate transaction shared with the workflow and propagate every error.
// Each run ID names one lifetime. External handlers must deduplicate by run and key.
package saga

import (
	"context"
	"database/sql"
	"errors"
)

// Undo identifies the compensating operation and its immutable arguments.
type Undo struct {
	Run, Key, Kind string
	Payload        []byte
}

var (
	ErrClosed = errors.New("saga is no longer accepting steps")
	ErrReuse  = errors.New("compensation key already has different arguments")
)

func Install(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS saga_runs(
 run TEXT PRIMARY KEY NOT NULL CHECK(run<>''), phase TEXT NOT NULL CHECK(phase IN ('forward','rollback','committed')));
 CREATE TABLE IF NOT EXISTS saga_steps(
 seq INTEGER PRIMARY KEY AUTOINCREMENT, run TEXT NOT NULL REFERENCES saga_runs(run),
 key TEXT NOT NULL CHECK(key<>''),kind TEXT NOT NULL CHECK(kind<>''),payload BLOB,
 undone INTEGER NOT NULL DEFAULT 0, UNIQUE(run,key));
 CREATE INDEX IF NOT EXISTS saga_head ON saga_steps(run,seq) WHERE undone=0;`)
	return err
}

// Start creates a new run. Reusing a retired run ID is an error.
func Start(ctx context.Context, tx *sql.Tx, run string) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO saga_runs VALUES(?,'forward')", run)
	return err
}

// Confirm records a successful step once. Resolve uncertain external outcomes
// before confirming a step or failing the workflow.
func Confirm(ctx context.Context, tx *sql.Tx, u Undo) error {
	var match bool
	err := tx.QueryRowContext(ctx, "SELECT kind=? AND payload IS ? FROM saga_steps WHERE run=? AND key=?", u.Kind, u.Payload, u.Run, u.Key).Scan(&match)
	if err == nil {
		if !match {
			return ErrReuse
		}
		return nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO saga_steps(run,key,kind,payload)
 SELECT run,?,?,? FROM saga_runs WHERE run=? AND phase='forward'`, u.Key, u.Kind, u.Payload, u.Run)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrClosed
	}
	return err
}

// Finish seals a successful run or freezes its compensation stack on failure.
// Repeating the same decision is safe. A contradictory decision fails.
func Finish(ctx context.Context, tx *sql.Tx, run string, success bool) error {
	phase := "rollback"
	if success {
		phase = "committed"
	}
	res, err := tx.ExecContext(ctx, "UPDATE saga_runs SET phase=? WHERE run=? AND phase IN ('forward',?)", phase, run, phase)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return ErrClosed
	}
	return err
}

const head = `SELECT s.seq FROM saga_steps s JOIN saga_runs r USING(run)
 WHERE s.run=? AND r.phase='rollback' AND s.undone=0 ORDER BY s.seq DESC LIMIT 1`

// Next returns the same step until Ack succeeds. Commit before invoking the
// external compensator. Concurrent retries can observe the same key.
func Next(ctx context.Context, tx *sql.Tx, run string) (Undo, bool, error) {
	var u Undo
	err := tx.QueryRowContext(ctx, "SELECT run,key,kind,payload FROM saga_steps WHERE seq=("+head+")", run).Scan(&u.Run, &u.Key, &u.Kind, &u.Payload)
	if errors.Is(err, sql.ErrNoRows) {
		return Undo{}, false, nil
	}
	return u, err == nil, err
}

// Ack retires only the current step of this run after external success.
func Ack(ctx context.Context, tx *sql.Tx, run, key string) (bool, error) {
	res, err := tx.ExecContext(ctx, "UPDATE saga_steps SET undone=1 WHERE seq=("+head+") AND key=?", run, key)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
