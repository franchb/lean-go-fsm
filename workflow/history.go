package workflow

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"github.com/franchb/lean-go-fsm/internal/journal"
)

// HistoryEntry is one committed command, including its ordered output intents.
type HistoryEntry = journal.Entry[Decision]

// History is an independent snapshot of the committed log. BaseVersion may
// be nonzero after compaction or installation on an older run. BaseOrdinal
// counts the upgrades already included in Initial.
type History struct {
	Run         string
	BaseVersion int64
	BaseOrdinal int64
	Initial     []byte
	Entries     []HistoryEntry
	Upgrades    []UpgradeRecord
	Version     int64
	Snapshot    []byte
}

// ErrDiverged identifies a gap, inconsistent log or handler disagreement.
var ErrDiverged = errors.New("workflow replay diverged")

// ReadHistory reads a consistent prefix and its current snapshot. Release
// the read transaction before running any application callbacks.
func ReadHistory(ctx context.Context, store Store, run string) (History, error) {
	db, _, err := database(store)
	if err != nil {
		return History{}, err
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return History{}, err
	}
	defer tx.Rollback()
	h := History{Run: run}
	if err := tx.QueryRowContext(ctx, `SELECT version,snapshot,COALESCE((SELECT included FROM fsm_history_cuts WHERE run=$1),0)
		FROM fsm_runs WHERE id=$1`, run).Scan(&h.Version, &h.Snapshot, &h.BaseOrdinal); err != nil {
		return History{}, err
	}
	rows, err := tx.QueryContext(ctx, "SELECT version,checkpoint,entry FROM fsm_history WHERE run=$1 ORDER BY version", run)
	if err != nil {
		return History{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var version int64
		var checkpoint []byte
		var data sql.NullString
		if err := rows.Scan(&version, &checkpoint, &data); err != nil {
			return History{}, err
		}
		if !data.Valid && h.Initial == nil && len(h.Entries) == 0 {
			h.BaseVersion, h.Initial = version, checkpoint
			continue
		}
		var e HistoryEntry
		if json.Unmarshal([]byte(data.String), &e) != nil || e.Version != version {
			return History{}, fmt.Errorf("%w: invalid entry at version %d", ErrDiverged, version)
		}
		h.Entries = append(h.Entries, e)
	}
	if err := rows.Err(); err != nil {
		return History{}, err
	}
	if err := checkRows(ctx, tx, "SELECT ordinal,version,name,prior,revised FROM fsm_upgrades WHERE run=$1 AND ordinal>COALESCE((SELECT included FROM fsm_history_cuts WHERE run=$1),0) ORDER BY ordinal", run, func(row *sql.Rows) error {
		var u UpgradeRecord
		if err := row.Scan(&u.Ordinal, &u.Version, &u.Name, &u.Before, &u.After); err != nil {
			return err
		}
		h.Upgrades = append(h.Upgrades, u)
		return nil
	}); err != nil {
		return History{}, err
	}
	if err := tx.Commit(); err != nil {
		return History{}, err
	}
	if h.Initial == nil {
		return History{}, fmt.Errorf("%w: missing checkpoint", ErrDiverged)
	}
	return h, nil
}

func (h History) validate() error {
	if h.BaseOrdinal < 0 || h.BaseVersion < 0 || h.Version < h.BaseVersion || h.Version-h.BaseVersion != int64(len(h.Entries)) || h.Initial == nil {
		return fmt.Errorf("%w: incomplete history", ErrDiverged)
	}
	var seq int64
	ids := make(map[string]bool)
	for i, e := range h.Entries {
		v := h.BaseVersion + int64(i) + 1
		if e.Version != v || e.ID == "" || ids[e.ID] || e.Sequence <= seq {
			return fmt.Errorf("%w: invalid command at version %d", ErrDiverged, v)
		}
		ids[e.ID], seq = true, e.Sequence
	}
	return nil
}

// Replay reruns a pure handler and returns the reconstructed snapshot only
// if every decision and the final snapshot agree. It never dispatches effects,
// arms timers, appends receipts or writes to a store.
// Supply the named plans for any live upgrades in this history.
func (h History) Replay(step Step, plans ...UpgradePlan) ([]byte, error) {
	if step == nil {
		return nil, errors.New("missing replay handler")
	}
	if err := h.validate(); err != nil {
		return nil, err
	}
	boundaries, err := newBoundaries(h.BaseOrdinal, h.Upgrades, plans)
	if err != nil {
		return nil, err
	}
	raw, err := boundaries.apply(h.BaseVersion, bytes.Clone(h.Initial))
	if err != nil {
		return nil, err
	}
	for _, e := range h.Entries {
		v := e.Version
		got, err := step(raw, e.Input)
		if err != nil {
			return nil, fmt.Errorf("%w at version %d: %w", ErrDiverged, v, err)
		}
		if !reflect.DeepEqual(got, e.Decision) {
			return nil, fmt.Errorf("%w: decision at version %d", ErrDiverged, v)
		}
		raw, err = boundaries.apply(v, got.Snapshot)
		if err != nil {
			return nil, err
		}
	}
	if len(boundaries.pending) != 0 || !bytes.Equal(raw, h.Snapshot) {
		return nil, fmt.Errorf("%w: final snapshot", ErrDiverged)
	}
	return bytes.Clone(raw), nil
}
