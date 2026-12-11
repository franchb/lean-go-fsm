package sqliteoutbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
		return tx.QueryRowContext(ctx, `INSERT INTO command_admissions(upload_id,sequence,command_id,input,pending)
            SELECT ?,COALESCE(MAX(sequence),0)+1,?,?,? FROM command_admissions WHERE upload_id=?
            RETURNING sequence`, instanceID, commandID, input, !a.Committed, instanceID).Scan(&a.Sequence)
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
	return s.consumeNext(ctx, instanceID, func(tx *sql.Tx, a Admission) (receiptResult, error) {
		v, err := apply(tx, a)
		return receiptResult{v, OutcomeUnknown}, err
	})
}

// ConsumeNextWithDecision records the model decision returned by apply in the
// same transaction as the snapshot, intents and version. Refusal can commit.
func (s *Queue[T]) ConsumeNextWithDecision(ctx context.Context, instanceID string, apply func(*sql.Tx, Admission) (CommandDecision, error)) (Admission, bool, error) {
	return s.consumeNext(ctx, instanceID, func(tx *sql.Tx, a Admission) (receiptResult, error) {
		d, err := apply(tx, a)
		return d.receipt(), err
	})
}

func (s *Queue[T]) consumeNext(ctx context.Context, instanceID string, apply func(*sql.Tx, Admission) (receiptResult, error)) (Admission, bool, error) {
	a := Admission{InstanceID: instanceID, Outcome: OutcomePending}
	err := s.Transaction(ctx, func(tx *sql.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT a.sequence,a.command_id,a.input FROM command_admissions a
            WHERE a.upload_id=? AND a.pending=1
            ORDER BY a.sequence LIMIT 1`, instanceID).Scan(&a.Sequence, &a.CommandID, &a.Input)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		result, err := apply(tx, a)
		if err != nil {
			return err
		}
		a.Version, a.Outcome = result.version, result.outcome
		if err := recordReceipt(ctx, tx, instanceID, a.CommandID, a.Input, result); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "UPDATE command_admissions SET pending=0 WHERE upload_id=? AND sequence=?", instanceID, a.Sequence)
		return err
	})
	if err != nil || a.Sequence == 0 {
		return Admission{}, false, err
	}
	a.Committed = true
	return a, true, nil
}
