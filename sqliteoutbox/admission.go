package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/franchb/lean-go-fsm/internal/commandblock"
	"github.com/franchb/lean-go-fsm/internal/turn"
)

// Admission identifies the same work before and after its transaction commits.
// Sequence starts at one per instance. Version is meaningful when Committed.
type Admission struct {
	InstanceID string
	Sequence   int64
	CommandID  string
	Input      string
	Committed  bool
	Version    int64
	Outcome    CommandOutcome
	Reply      string // Empty for untyped and pending commands.
	Reason     string // Empty for pending, accepted, legacy or unexplained decisions.
}

// Admit durably records input before dispatch. An identical retry returns the
// original sequence and current receipt. A receipt from ApplyOnce can be
// registered with the mailbox without dispatching the command a second time.
func (s *Queue[T]) Admit(ctx context.Context, instanceID, commandID, input string) (Admission, error) {
	if commandID == "" {
		return Admission{}, errors.New("empty command ID")
	}
	a := Admission{InstanceID: instanceID, CommandID: commandID, Input: input, Outcome: OutcomePending}
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		prior, found, err := lookupCommand(ctx, tx, instanceID, commandID)
		if err != nil {
			return err
		}
		if found {
			if prior.Input != input {
				return fmt.Errorf("%w: instance %q, command %q", ErrCommandReuse, instanceID, commandID)
			}
			a = prior
			if a.Sequence != 0 {
				return nil
			}
		}
		err = tx.QueryRowContext(ctx, `INSERT INTO command_admissions(upload_id,sequence,command_id,input,pending)
            SELECT ?,COALESCE(MAX(sequence),0)+1,?,?,? FROM command_admissions WHERE upload_id=?
            RETURNING sequence`, instanceID, commandID, input, !a.Committed, instanceID).Scan(&a.Sequence)
		if err != nil || a.Committed {
			return err
		}
		return turn.Admit(ctx, tx, instanceID)
	})
	if err != nil {
		return Admission{}, err
	}
	return a, nil
}

// RequireDrained protects a direct snapshot write from overtaking admitted work.
// Call it inside the same immediate transaction as the direct dispatch.
func (s *Queue[T]) RequireDrained(ctx context.Context, tx *sql.Tx, instanceID string) error {
	var pending bool
	if err := tx.QueryRowContext(ctx,
		"SELECT EXISTS(SELECT 1 FROM command_admissions WHERE upload_id=? AND pending=1)", instanceID).Scan(&pending); err != nil {
		return err
	}
	if pending {
		return ErrCommandPending
	}
	return nil
}

// ConsumeNext dispatches the oldest pending command for instanceID in an
// immediate SQLite transaction. apply must persist the snapshot and ordered
// effect intents using tx and return the snapshot version. A callback or commit
// error leaves the command available for retry. An empty mailbox returns false.
// Run external effect handlers only after commit through the outbox.
func (s *Queue[T]) ConsumeNext(ctx context.Context, instanceID string, apply func(*sql.Tx, Admission) (int64, error)) (Admission, bool, error) {
	return s.consumeNext(ctx, &instanceID, func(tx *sql.Tx, a Admission) (receiptResult, error) {
		v, err := apply(tx, a)
		return receiptResult{version: v, outcome: OutcomeUnknown}, err
	})
}

// ConsumeNextWithDecision records the model decision returned by apply in the
// same transaction as the snapshot, intents and version. Refusal can commit.
func (s *Queue[T]) ConsumeNextWithDecision(ctx context.Context, instanceID string, apply func(*sql.Tx, Admission) (CommandDecision, error)) (Admission, bool, error) {
	return s.consumeWithDecision(ctx, &instanceID, apply)
}

// ConsumeAny discovers an instance with pending incoming work and dispatches
// its FIFO head in one immediate transaction. Use one model per database.
// An empty database returns false. A callback or commit error leaves the head pending.
func (s *Queue[T]) ConsumeAny(ctx context.Context, apply func(*sql.Tx, Admission) (CommandDecision, error)) (Admission, bool, error) {
	return s.consumeWithDecision(ctx, nil, apply)
}

func (s *Queue[T]) consumeWithDecision(ctx context.Context, instanceID *string, apply func(*sql.Tx, Admission) (CommandDecision, error)) (Admission, bool, error) {
	return s.consumeNext(ctx, instanceID, func(tx *sql.Tx, a Admission) (receiptResult, error) {
		d, err := apply(tx, a)
		return d.receipt(), err
	})
}

func (s *Queue[T]) consumeNext(ctx context.Context, instanceID *string, apply func(*sql.Tx, Admission) (receiptResult, error)) (Admission, bool, error) {
	a := Admission{Outcome: OutcomePending}
	var blocked bool
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		// Exclude the whole run, including any commands behind the blocked head.
		const pending = `SELECT upload_id,sequence,command_id,input FROM command_admissions a
			WHERE pending=1 AND NOT EXISTS (SELECT 1 FROM fsm_blocked_commands b WHERE b.run=a.upload_id)`
		var row *sql.Row
		if instanceID == nil {
			row = tx.QueryRowContext(ctx, pending+` AND upload_id=(
				SELECT t.run FROM fsm_turns t
				WHERE NOT EXISTS (SELECT 1 FROM fsm_blocked_commands b WHERE b.run=t.run)
				AND EXISTS (SELECT 1 FROM command_admissions a WHERE a.upload_id=t.run AND pending=1)
				ORDER BY ticket LIMIT 1) ORDER BY sequence LIMIT 1`)
		} else {
			row = tx.QueryRowContext(ctx, pending+" AND upload_id=? ORDER BY sequence LIMIT 1", *instanceID)
		}
		err := row.Scan(&a.InstanceID, &a.Sequence, &a.CommandID, &a.Input)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// Unlike a portable Step, a queue callback can write through tx. Undo
		// those writes before committing only the isolation metadata.
		if _, err := tx.ExecContext(ctx, "SAVEPOINT dispatch"); err != nil {
			return err
		}
		result, err := apply(tx, a)
		if err != nil {
			block, ok := commandblock.FromError(err, a.InstanceID, a.CommandID, a.Sequence)
			if !ok {
				return err
			}
			if _, err := tx.ExecContext(ctx, "ROLLBACK TO dispatch"); err != nil {
				return err
			}
			blocked = true
			return commandblock.Record(ctx, tx, block)
		}
		a.Version, a.Outcome, a.Reason, a.Reply = result.version, result.outcome, result.reason, result.reply
		if err := recordReceipt(ctx, tx, a.InstanceID, a.CommandID, a.Input, result); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE command_admissions SET pending=0 WHERE upload_id=? AND sequence=?", a.InstanceID, a.Sequence)
		if err != nil {
			return err
		}
		return turn.SQLite.Advance(ctx, tx, a.InstanceID)
	})
	if err != nil || a.Sequence == 0 {
		return Admission{}, false, err
	}
	if blocked {
		return Admission{}, false, commandblock.ErrBlocked
	}
	a.Committed = true
	return a, true, nil
}
