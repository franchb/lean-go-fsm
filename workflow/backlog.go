package workflow

import (
	"context"
	"errors"
)

// Backlog is a point-in-time count. Leased effects are still outstanding.
type Backlog struct {
	Commands int64 `json:"commands"`
	Effects  int64 `json:"effects"`
}

// Inspect reports queue depth on either built-in store.
func Inspect(ctx context.Context, s Store) (Backlog, error) {
	var b Backlog
	var err error
	switch db := s.(type) {
	case postgres:
		err = db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM fsm_commands WHERE version IS NULL),(SELECT count(*) FROM fsm_effects)`).Scan(&b.Commands, &b.Effects)
	case sqlite:
		err = db.queue.DB().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM command_admissions WHERE pending=1),(SELECT count(*) FROM outbox)`).Scan(&b.Commands, &b.Effects)
	default:
		err = errors.New("store does not support backlog inspection")
	}
	return b, err
}
