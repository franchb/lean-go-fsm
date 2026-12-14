package workflow

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

// ErrHistoryChanged reports a concurrent dispatch, upgrade or compaction.
var ErrHistoryChanged = errors.New("workflow history changed during verification")

// CompactHistory replaces the journal through a committed command version
// with a verified checkpoint, including upgrades at that version. It never
// deletes receipts, idempotency keys, pending work or upgrade audit records.
// The removed command history cannot be reconstructed from this database.
func CompactHistory(ctx context.Context, s Store, run string, through int64, step Step, plans ...UpgradePlan) error {
	h, err := ReadHistory(ctx, s, run)
	if err != nil {
		return err
	}
	if through <= h.BaseVersion || through > h.Version {
		return errors.New("compaction requires a version after the checkpoint and through the live tip")
	}
	// Execute user code before taking any writer lock. Verify even the suffix
	// so a diverging history can never become the new root of trust.
	if _, err := h.Replay(step, plans...); err != nil {
		return err
	}
	checkpoint := h.Entries[through-h.BaseVersion-1].Decision.Snapshot
	included := h.BaseOrdinal
	for _, u := range h.Upgrades {
		if u.Version > through {
			break
		}
		checkpoint, included = u.After, u.Ordinal
	}
	db, q, err := database(s)
	if err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := h.lockUnchanged(ctx, tx, q); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM fsm_history WHERE run=$1 AND version<=$2", run, through); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO fsm_history(run,version,checkpoint) VALUES($1,$2,$3)", run, through, checkpoint); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO fsm_history_cuts(run,included) VALUES($1,$2)
		ON CONFLICT(run) DO UPDATE SET included=excluded.included`, run, included); err != nil {
		return err
	}
	return tx.Commit()
}

// Journal rows are immutable between cuts. Check both endpoints and the
// upgrade ordinal, including multiple conversions at one command version.
func (h History) lockUnchanged(ctx context.Context, tx *sql.Tx, q turn.Queue) error {
	query := "SELECT version,snapshot FROM fsm_runs WHERE id=$1"
	if q == turn.Postgres {
		query += " FOR UPDATE"
	}
	var version, base, ordinal int64
	var raw []byte
	if err := tx.QueryRowContext(ctx, query, h.Run).Scan(&version, &raw); err != nil {
		return err
	}
	if err := tx.QueryRowContext(ctx, `SELECT MIN(version),
		(SELECT COALESCE(MAX(ordinal),0) FROM fsm_upgrades WHERE run=$1)
		FROM fsm_history WHERE run=$1`, h.Run).Scan(&base, &ordinal); err != nil {
		return err
	}
	if version != h.Version || !bytes.Equal(raw, h.Snapshot) || base != h.BaseVersion || ordinal != h.BaseOrdinal+int64(len(h.Upgrades)) {
		return ErrHistoryChanged
	}
	return nil
}
