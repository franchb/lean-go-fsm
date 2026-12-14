package workflow

import (
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

var (
	// ErrArchived prevents new commands and live upgrades after termination.
	ErrArchived = turn.ErrArchived
	// ErrNotTerminal means the application rejected the live snapshot.
	ErrNotTerminal = errors.New("workflow is not terminal")
	// ErrOutstanding means a command, effect or timer is unresolved.
	ErrOutstanding = errors.New("workflow still has outstanding work")
)

// IsArchived returns sql.ErrNoRows for an unknown run.
func IsArchived(ctx context.Context, s Store, run string) (bool, error) {
	db, _, err := database(s)
	if err != nil {
		return false, err
	}
	var archived bool
	err = db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM fsm_archives WHERE run=$1) FROM fsm_runs WHERE id=$1", run).Scan(&archived)
	return archived, err
}

func lockSnapshot(ctx context.Context, tx *sql.Tx, q turn.Queue, run string) (int64, []byte, error) {
	query := "SELECT version,snapshot FROM fsm_runs WHERE id=$1"
	if q == turn.Postgres {
		query += " FOR UPDATE"
	}
	var version int64
	var raw []byte
	err := tx.QueryRowContext(ctx, query, run).Scan(&version, &raw)
	return version, raw, err
}

func drained(ctx context.Context, tx *sql.Tx, q turn.Queue, run string) error {
	work := "EXISTS(SELECT 1 FROM command_admissions WHERE upload_id=$1 AND pending=1) OR EXISTS(SELECT 1 FROM outbox WHERE upload_id=$1)"
	if q == turn.Postgres {
		work = "EXISTS(SELECT 1 FROM fsm_commands WHERE run=$1 AND version IS NULL) OR EXISTS(SELECT 1 FROM fsm_effects WHERE run=$1)"
	}
	var pending bool
	if err := tx.QueryRowContext(ctx, "SELECT "+work+" OR EXISTS(SELECT 1 FROM fsm_timers WHERE run=$1)", run).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return ErrOutstanding
	}
	return nil
}

// ArchiveRun permanently seals a terminal, drained run in place. The pure
// terminal predicate runs under the writer lock. A repeated call returns
// false, nil. No snapshot, receipt or history row is removed.
func ArchiveRun(ctx context.Context, s Store, run string, terminal func([]byte) bool) (bool, error) {
	if terminal == nil {
		return false, errors.New("missing terminal predicate")
	}
	db, q, err := database(s)
	if err != nil {
		return false, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	version, raw, err := lockSnapshot(ctx, tx, q, run)
	if err != nil {
		return false, err
	}
	if err := turn.RequireActive(ctx, tx, run); err != nil {
		if errors.Is(err, ErrArchived) {
			return false, nil
		}
		return false, err
	}
	if !terminal(raw) {
		return false, ErrNotTerminal
	}
	if err := drained(ctx, tx, q, run); err != nil {
		return false, err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO fsm_archives(run,version) VALUES($1,$2)", run, version); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
