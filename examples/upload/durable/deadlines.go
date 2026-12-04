package durable

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strconv"
	"time"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
)

const deadlineSchema = `CREATE TABLE deadlines (
	upload_id TEXT PRIMARY KEY NOT NULL REFERENCES uploads(id),
	attempt TEXT NOT NULL,
	due_sec INTEGER NOT NULL,
	due_nsec INTEGER NOT NULL CHECK (due_nsec BETWEEN 0 AND 999999999)
);
CREATE INDEX deadlines_due ON deadlines(due_sec, due_nsec, upload_id);`

func (s *Store) initialize(tx *sql.Tx) error {
	if _, err := tx.Exec(schema); err != nil {
		return err
	}
	if err := migrateParking(tx); err != nil {
		return err
	}
	return s.initializeDeadlines(tx)
}

func (s *Store) initializeDeadlines(tx *sql.Tx) error {
	var exists bool
	if err := tx.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table' AND name='deadlines')").Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	if _, err := tx.Exec(deadlineSchema); err != nil {
		return err
	}
	// Alpha.4 never persisted the arm time. Make legacy waiters due at upgrade.
	now := s.options.Now()
	rows, err := tx.Query("SELECT id, snapshot FROM uploads")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var data []byte
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		var session upload.Session
		if err := json.Unmarshal(data, &session); err != nil {
			return fmt.Errorf("upgrade upload %q: %w", id, err)
		}
		if machine.InState(session.State, machine.NodeAwaitingAck()) {
			if err := arm(context.Background(), tx, id, session.Data.Attempt, now); err != nil {
				return err
			}
		}
	}
	return rows.Err()
}

// Decimal text preserves the full UInt64 token through SQLite's signed integer API.
func arm(ctx context.Context, tx *sql.Tx, id string, attempt uint64, due time.Time) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO deadlines(upload_id, attempt, due_sec, due_nsec) VALUES (?, ?, ?, ?)
		ON CONFLICT(upload_id) DO UPDATE SET attempt=excluded.attempt, due_sec=excluded.due_sec, due_nsec=excluded.due_nsec
		WHERE deadlines.attempt <> excluded.attempt`, id, strconv.FormatUint(attempt, 10), due.Unix(), due.Nanosecond())
	return err
}

func disarm(ctx context.Context, tx *sql.Tx, id string, attempt uint64) error {
	_, err := tx.ExecContext(ctx, "DELETE FROM deadlines WHERE upload_id=? AND attempt=?", id, strconv.FormatUint(attempt, 10))
	return err
}
