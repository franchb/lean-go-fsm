package executorsql

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
)

// StartupOperation is reserved for revision zero on an instance created by
// CreateOrRestore. Supply this ID to the generated StageStart.
const StartupOperation = "executor/startup/v1"

// Startup carries the result of a fresh StageStart. Payload may store
// additional immutable application data needed by the delivery worker.
type Startup struct {
	State   string
	Plan    Plan
	Payload []byte
}

// Instance describes the workflow at the serialized open. Restore returns
// the latest state and decision revision, even after the startup plan drains.
type Instance struct {
	State    string
	Revision uint64
	Created  bool
}

// CreateOrRestore runs stage only for the winner of a fresh insert.
// Perform all local entry writes through tx. Return the initial state and
// plan together. A lost commit reply is safe to retry with this workflow ID.
func (s *Store) CreateOrRestore(ctx context.Context, workflow string, stage func(tx *sql.Tx) (Startup, error)) (Instance, error) {
	return s.createOrRestore(ctx, workflow, stage, nil)
}

func (s *Store) createOrRestore(ctx context.Context, workflow string, stage func(*sql.Tx) (Startup, error),
	restore func(*sql.Tx, Instance) error) (Instance, error) {
	if !valid(workflow) || stage == nil {
		return Instance{}, errors.New("executorsql: invalid workflow or startup callback")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Instance{}, err
	}
	defer tx.Rollback()
	// The uncommitted reservation serializes creators before any handler
	// runs. Its placeholder state is replaced before commit.
	res, err := tx.ExecContext(ctx, `INSERT INTO fsm_executor_runs(workflow,state,revision)
        VALUES($1,'',0) ON CONFLICT(workflow) DO NOTHING`, workflow)
	if err != nil {
		return Instance{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return Instance{}, err
	}
	if n == 0 {
		state, rev, err := lock(ctx, tx, workflow)
		found := Instance{State: state, Revision: rev}
		if err == nil && restore != nil {
			err = restore(tx, found)
		}
		return found, err
	}
	start, err := stage(tx)
	if err != nil {
		return Instance{}, err
	}
	if err = saveStartup(ctx, tx, workflow, start); err != nil {
		return Instance{}, err
	}
	if err = tx.Commit(); err != nil {
		return Instance{}, errors.Join(ErrUnknown, err)
	}
	return Instance{State: start.State, Created: true}, nil
}

func saveStartup(ctx context.Context, tx *sql.Tx, w string, start Startup) error {
	p := start.Plan
	if !valid(start.State) || p.Workflow != w || p.Operation != StartupOperation || p.Next != 0 {
		return errors.New("executorsql: invalid initial state or startup plan")
	}
	for _, action := range p.Actions {
		if !valid(action) {
			return errors.New("executorsql: invalid startup action")
		}
	}
	raw, err := json.Marshal(p.Actions)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO fsm_executor_startup(workflow,actions,payload,total)
        VALUES($1,$2,$3,$4)`, w, raw, start.Payload, len(p.Actions)); err != nil {
		return err
	}
	return oneRow(tx.ExecContext(ctx, "UPDATE fsm_executor_runs SET state=$1 WHERE workflow=$2 AND revision=0 AND state=''", start.State, w))
}

// An existing alpha.39 workflow may already use this operation as a
// command. Only reserve it for instances with a separate startup record.
func checkStartupID(ctx context.Context, tx *sql.Tx, q Request) error {
	if q.Operation != StartupOperation {
		return nil
	}
	var found bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM fsm_executor_startup WHERE workflow=$1)", q.Workflow).Scan(&found); err != nil {
		return err
	}
	if found {
		return ErrConflict
	}
	return nil
}
