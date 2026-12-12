package durable

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/mattn/go-sqlite3"
)

// FireDue consumes the oldest due deadline. A currently enabled timeout updates
// its snapshot and enqueues the machine's actions in the same write transaction.
// The result is true when a deadline was consumed, including an obsolete one.
func (s *Store) FireDue(ctx context.Context) (bool, error) {
	var consumed bool
	err := s.queue.Transaction(ctx, func(tx *sql.Tx) error {
		now := s.options.Now()
		var id, token string
		err := tx.QueryRowContext(ctx, `SELECT upload_id, attempt FROM deadlines
			WHERE (due_sec, due_nsec) <= (?, ?) ORDER BY due_sec, due_nsec, upload_id LIMIT 1`,
			now.Unix(), now.Nanosecond()).Scan(&id, &token)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		attempt, err := strconv.ParseUint(token, 10, 64)
		if err != nil {
			return err
		}
		old, err := load(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := disarm(ctx, tx, id, attempt); err != nil {
			return err
		}
		consumed = true
		input := machine.InputTimeout(attempt)
		if machine.EnabledInput(old.Session.State, old.Session.Data, input) {
			_, err := s.advance(ctx, tx, id, old, input)
			return err
		}
		return nil
	})
	return consumed && err == nil, err
}

// RunTimers checks immediately, drains due deadlines, then polls for more.
// It retries SQLite lock contention on the next tick and stops on cancellation.
func (s *Store) RunTimers(ctx context.Context, interval time.Duration) error {
	if interval <= 0 {
		return errors.New("timer poll interval must be positive")
	}
	ticks := time.NewTicker(interval)
	defer ticks.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		consumed, err := s.FireDue(ctx)
		var sqliteErr sqlite3.Error
		if err != nil && !(errors.As(err, &sqliteErr) && (sqliteErr.Code == sqlite3.ErrBusy || sqliteErr.Code == sqlite3.ErrLocked)) {
			return err
		}
		if consumed {
			continue
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticks.C:
		}
	}
}
