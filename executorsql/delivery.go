package executorsql

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
)

// Plan and Key convert directly to the generated EffectPlan and DeliveryKey.
type Plan struct {
	Workflow, Operation string
	Actions             []string
	Next                int
}

type Key struct {
	Workflow, Operation string
	Ordinal             int
}

// Pending is a copy of the oldest incomplete plan. Payload is the optional
// immutable application data that was committed with that decision.
type Pending struct {
	Revision uint64
	Plan     Plan
	Payload  []byte
}

func (p Pending) Key() Key { return Key{p.Plan.Workflow, p.Plan.Operation, p.Plan.Next} }

// Head returns sql.ErrNoRows when there is no pending work. Completed plans
// and empty decisions never block a later revision.
func (s *Store) Head(ctx context.Context, w string) (Pending, error) {
	var raw, payload []byte
	var next, total int
	var id string
	var rev uint64
	err := s.db.QueryRowContext(ctx, `SELECT revision,operation,receipt,payload,done,total FROM fsm_executor_log
        WHERE workflow=$1 AND done<total ORDER BY revision LIMIT 1`, w).Scan(&rev, &id, &raw, &payload, &next, &total)
	if err != nil {
		return Pending{}, err
	}
	var r Receipt
	if err = json.Unmarshal(raw, &r); err != nil {
		return Pending{}, err
	}
	if err = r.validate(); err != nil {
		return Pending{}, err
	}
	if r.Workflow != w || r.Operation != id || r.Revision != rev || r.ExternalCount != total || next < 0 || next >= total {
		return Pending{}, errors.New("executorsql: inconsistent delivery record")
	}
	actions := slices.Clone(r.Actions[len(r.Actions)-total:])
	return Pending{rev, Plan{w, id, actions, next}, payload}, nil
}

// Ack acknowledges only the current occurrence of the earliest unfinished
// revision. On an ambiguous error reload Head. Never increment locally.
func (s *Store) Ack(ctx context.Context, key Key) error {
	// Use distinct parameters in appearance order for both database drivers.
	result, err := s.db.ExecContext(ctx, `UPDATE fsm_executor_log SET done=done+1
        WHERE workflow=$1 AND operation=$2 AND done=$3 AND done<total
        AND revision=(SELECT MIN(revision) FROM fsm_executor_log WHERE workflow=$4 AND done<total)`,
		key.Workflow, key.Operation, key.Ordinal, key.Workflow)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotHead
	}
	return nil
}

// DeliverNext runs the provider outside the transaction. A successful callback
// means it delivered exactly one occurrence. Bind the full stable key at the
// recipient. Crashes or concurrent workers can otherwise repeat an effect.
func (s *Store) DeliverNext(ctx context.Context, workflow string, send func(Pending) error) error {
	if send == nil {
		return errors.New("executorsql: nil delivery callback")
	}
	p, err := s.Head(ctx, workflow)
	if err != nil {
		return err
	}
	key := p.Key()
	if err = send(p); err != nil {
		return err
	}
	return s.Ack(ctx, key)
}
