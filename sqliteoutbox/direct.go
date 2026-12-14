package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/internal/turn"
)

// DispatchOnce reserves a sequence and saves an immediate decision under
// the same writer lock. An earlier admission wins, even if still pending.
// apply must perform any revision check and persist the snapshot and effects.
// An error rolls back the sequence and every application write.
func (s *Queue[T]) DispatchOnce(ctx context.Context, run, id, input string, apply func(*sql.Tx, Admission) (CommandDecision, error)) (Admission, error) {
	if id == "" || apply == nil {
		return Admission{}, errors.New("missing command ID or dispatch callback")
	}
	a := Admission{InstanceID: run, CommandID: id, Input: input, Outcome: OutcomePending}
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		prior, found, err := lookupCommand(ctx, tx, run, id)
		if err != nil {
			return err
		}
		if found {
			if prior.Input != input {
				return ErrCommandReuse
			}
			a = prior
			return nil
		}
		if err := s.RequireDrained(ctx, tx, run); err != nil {
			return err
		}
		a.Sequence, err = turn.SQLite.Append(ctx, tx, run, id, input, false)
		if err != nil {
			return err
		}
		d, err := apply(tx, a)
		if err != nil {
			return err
		}
		r := d.receipt()
		a.Committed, a.Version, a.Outcome, a.Reason, a.Reply = true, r.version, r.outcome, r.reason, r.reply
		return recordReceipt(ctx, tx, run, id, input, r)
	})
	if err != nil {
		return Admission{}, err
	}
	return a, nil
}
