package executorsql

import (
	"context"
	"database/sql"
	"errors"

	"github.com/franchb/lean-go-fsm/gotable"
)

// CommitLookup binds a strict monitor to this store's immutable decision
// history. Use a context that stays live for the lifetime of that binding.
// Final rejections do not have a revision and never consume monitor budget.
func (s *Store) CommitLookup(ctx context.Context) gotable.CommitLookup {
	return func(workflow string, revision uint64) (*gotable.CommitRecord, error) {
		r, err := s.Revision(ctx, workflow, revision)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return &gotable.CommitRecord{
			Workflow: r.Workflow, Operation: r.Operation, Revision: r.Revision, Before: r.Before,
			Event: r.Event, State: r.State, Result: r.Result, Actions: r.Actions,
		}, nil
	}
}
