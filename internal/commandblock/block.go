// Package commandblock shares command isolation metadata between the two SQL stores.
package commandblock

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

// BlockedCommand identifies a pending FIFO head without exposing its payload.
type BlockedCommand struct {
	Run, ID  string
	Sequence int64
	Reason   string
}

var ErrBlocked = errors.New("command blocked for recovery")

type request string

func (r request) Error() string { return "block command: " + string(r) }

// Block requests isolation. Only the transaction owner can report ErrBlocked.
func Block(reason string) error {
	if strings.TrimSpace(reason) == "" || !utf8.ValidString(reason) || strings.ContainsRune(reason, 0) {
		return errors.New("blocking a command requires a nonempty UTF-8 reason without NUL")
	}
	return request(reason)
}

// FromError extracts only the public reason, never the surrounding error text.
func FromError(err error, run, id string, sequence int64) (BlockedCommand, bool) {
	reason, ok := errors.AsType[request](err)
	return BlockedCommand{Run: run, ID: id, Sequence: sequence, Reason: string(reason)}, ok
}

func Record(ctx context.Context, tx *sql.Tx, b BlockedCommand) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO fsm_blocked_commands(run,command_id,seq,reason) VALUES($1,$2,$3,$4)",
		b.Run, b.ID, b.Sequence, b.Reason)
	return err
}

func List(ctx context.Context, db *sql.DB) ([]BlockedCommand, error) {
	rows, err := db.QueryContext(ctx, "SELECT run,command_id,seq,reason FROM fsm_blocked_commands ORDER BY run")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var blocked []BlockedCommand
	for rows.Next() {
		var b BlockedCommand
		if err := rows.Scan(&b.Run, &b.ID, &b.Sequence, &b.Reason); err != nil {
			return nil, err
		}
		blocked = append(blocked, b)
	}
	return blocked, rows.Err()
}

// Retry atomically releases only the matching head. It never rewrites the admission.
func Retry(ctx context.Context, db *sql.DB, run, id string) (bool, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, "DELETE FROM fsm_blocked_commands WHERE run=$1 AND command_id=$2", run, id)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	if err != nil || n != 1 {
		return false, err
	}
	if err := Clear(ctx, tx, run, id); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}
