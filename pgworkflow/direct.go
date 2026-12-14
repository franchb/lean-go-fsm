package pgworkflow

import (
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

// DispatchOnce calls a pure, version-aware step under the run lock only for
// new commands with an empty FIFO. Failed steps roll back admission too.
func DispatchOnce(ctx context.Context, db *sql.DB, run, id, input string, step func(int64, []byte, string) (Decision, error)) (Receipt, error) {
	if id == "" || step == nil {
		return Receipt{}, errors.New("missing command ID or dispatch callback")
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, err
	}
	defer tx.Rollback()
	var version int64
	var raw []byte
	if err := tx.QueryRowContext(ctx, "SELECT version,snapshot FROM fsm_runs WHERE id=$1 FOR UPDATE", run).Scan(&version, &raw); err != nil {
		return Receipt{}, err
	}
	r, err := read(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM fsm_commands WHERE run=$1 AND id=$2", run, id))
	if err == nil {
		if r.Input != input {
			return Receipt{}, ErrReuse
		}
		return r, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, err
	}
	var pending bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM fsm_commands WHERE run=$1 AND version IS NULL)", run).Scan(&pending); err != nil {
		return Receipt{}, err
	}
	if pending {
		return Receipt{}, ErrBusy
	}
	r = Receipt{Run: run, ID: id, Input: input}
	r.Sequence, err = turn.Postgres.Append(ctx, tx, run, id, input, true)
	if err != nil {
		return Receipt{}, err
	}
	d, err := step(version, raw, input)
	if err != nil {
		return Receipt{}, err
	}
	return commitDecision(ctx, tx, r, version, d)
}
