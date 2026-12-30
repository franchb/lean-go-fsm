package executorsql

import (
	"bytes"
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/checkpoint"
)

// RejectionPolicy returns a nonempty stable reason to permanently reject a
// disabled command. An empty reason leaves the operation open for retry.
type RejectionPolicy func(q Request, state string, revision uint64) string

type Rejection struct {
	Request
	State    string
	Revision uint64
	Reason   string
}

func finalize(ctx context.Context, tx *sql.Tx, q Request, state string, rev uint64, policy RejectionPolicy) (Result, error) {
	if policy == nil {
		return Result{}, nil
	}
	if _, err := tx.ExecContext(ctx, "ROLLBACK TO SAVEPOINT executor_stage"); err != nil {
		return Result{}, err
	}
	copyQ := q
	copyQ.Input = bytes.Clone(q.Input)
	reason := policy(copyQ, state, rev)
	if reason == "" {
		return Result{}, nil
	}
	if !valid(reason) {
		return Result{}, errors.New("executorsql: invalid rejection reason")
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO fsm_executor_rejections(workflow,operation,event,input,state,revision,reason)
        VALUES($1,$2,$3,$4,$5,$6,$7)`, q.Workflow, q.Operation, q.Event, q.Input, state, rev, reason)
	if err != nil {
		return Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, errors.Join(ErrUnknown, err)
	}
	return Result{Rejection: &Rejection{q, state, rev, reason}}, nil
}

func rejected(ctx context.Context, db queryer, w, op string) (Rejection, error) {
	var r Rejection
	r.Workflow, r.Operation = w, op
	err := db.QueryRowContext(ctx, `SELECT event,input,state,revision,reason FROM fsm_executor_rejections
        WHERE workflow=$1 AND operation=$2`, w, op).Scan(&r.Event, &r.Input, &r.State, &r.Revision, &r.Reason)
	return r, err
}

// Both tables share the same exclusive workflow lock during writes.
func replay(ctx context.Context, tx *sql.Tx, q Request) (Result, error) {
	r, err := lookup(ctx, tx, q.Workflow, q.Operation)
	if err == nil {
		if !r.matches(q) {
			return Result{}, ErrConflict
		}
		return Result{Receipt: &r, Replay: true}, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Result{}, err
	}
	x, err := rejected(ctx, tx, q.Workflow, q.Operation)
	if errors.Is(err, sql.ErrNoRows) {
		return Result{}, nil
	}
	if err != nil {
		return Result{}, err
	}
	if x.Event != q.Event || !bytes.Equal(x.Input, q.Input) {
		return Result{}, ErrConflict
	}
	return Result{Rejection: &x, Replay: true}, nil
}

// ErrUnauthorized means the retained rejection no longer matches the supplied policy.
var ErrUnauthorized = errors.New("executorsql: unverified rejection policy")

// Outcomes reads only committed records for checkpoint.ConfirmOutcome.
// Missing evidence returns sql.ErrNoRows. Authorize a rejection against
// its original state and request. A nil policy accepts decisions only.
func (s *Store) Outcomes(ctx context.Context, policy RejectionPolicy) checkpoint.OutcomeLookup {
	return func(w, op string) (checkpoint.OutcomeRecord, error) {
		r, err := s.Lookup(ctx, w, op)
		if err == nil {
			return checkpoint.OutcomeRecord{Decision: &checkpoint.CommandRecord{Workflow: r.Workflow, Operation: r.Operation, Event: r.Event, Input: r.Input, Committed: true}}, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return checkpoint.OutcomeRecord{}, err
		}
		x, err := rejected(ctx, s.db, w, op)
		if err != nil {
			return checkpoint.OutcomeRecord{}, err
		}
		q := x.Request
		q.Input = bytes.Clone(q.Input)
		if policy == nil || !valid(x.Reason) || policy(q, x.State, x.Revision) != x.Reason {
			return checkpoint.OutcomeRecord{}, ErrUnauthorized
		}
		return checkpoint.OutcomeRecord{Rejection: &checkpoint.FinalRejection{
			CommandRecord: checkpoint.CommandRecord{Workflow: w, Operation: op, Event: x.Event, Input: x.Input, Committed: true},
			State:         x.State, Revision: x.Revision, Reason: x.Reason,
		}}, nil
	}
}
