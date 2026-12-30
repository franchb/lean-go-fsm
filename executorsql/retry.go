package executorsql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"time"

	native "github.com/franchb/lean-go-fsm/executorsql/internal/native"
)

var (
	ErrParked    = errors.New("executorsql: head is parked")
	ErrDeferred  = errors.New("executorsql: retry not due")
	ErrStalePark = errors.New("executorsql: missing or changed parking record")
)

// RetryPolicy is saved on the first policy-based claim for an occurrence.
// Attempts count leases, including a lease abandoned after process exit.
// A zero policy keeps ordinary unbounded claims with manual parking only.
type RetryPolicy struct {
	MaxAttempts            uint32
	InitialDelay, MaxDelay time.Duration
}

func (p RetryPolicy) valid() bool {
	return p == (RetryPolicy{}) || (p.MaxAttempts > 0 && p.InitialDelay > 0 && p.MaxDelay >= p.InitialDelay)
}

func (p RetryPolicy) delay(n uint32) time.Duration {
	d := p.InitialDelay
	for n > 1 && d < p.MaxDelay {
		if d > p.MaxDelay/2 {
			return p.MaxDelay
		}
		d *= 2
		n--
	}
	return d
}

// Parked identifies a particular operator intervention. Requeue the complete
// record. Parking the same occurrence again issues a different ParkID.
type Parked struct {
	Key      Key
	ParkID   int64
	Reason   string
	Attempts uint32
}

type schedule struct {
	Parked
	policy RetryPolicy
	due    int64
}

func loadSchedule(ctx context.Context, tx *sql.Tx, key Key) (schedule, error) {
	r := schedule{Parked: Parked{Key: key}}
	err := tx.QueryRowContext(ctx, `SELECT attempts,cap,initial_delay,max_delay,due,park_id,reason
        FROM fsm_executor_retry WHERE workflow=$1 AND operation=$2 AND ordinal=$3`,
		key.Workflow, key.Operation, key.Ordinal).Scan(&r.Attempts, &r.policy.MaxAttempts, &r.policy.InitialDelay, &r.policy.MaxDelay, &r.due, &r.ParkID, &r.Reason)
	if errors.Is(err, sql.ErrNoRows) {
		return r, nil
	}
	if err == nil && !r.policy.valid() {
		return r, errors.New("executorsql: invalid stored retry policy")
	}
	return r, err
}

func (r schedule) save(ctx context.Context, tx *sql.Tx) error {
	return oneRow(tx.ExecContext(ctx, `INSERT INTO fsm_executor_retry
        (workflow,operation,ordinal,attempts,cap,initial_delay,max_delay,due,park_id,reason)
        VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
        ON CONFLICT(workflow) DO UPDATE SET operation=excluded.operation,ordinal=excluded.ordinal,
        attempts=excluded.attempts,cap=excluded.cap,initial_delay=excluded.initial_delay,
        max_delay=excluded.max_delay,due=excluded.due,park_id=excluded.park_id,reason=excluded.reason`,
		r.Key.Workflow, r.Key.Operation, r.Key.Ordinal, r.Attempts, r.policy.MaxAttempts,
		int64(r.policy.InitialDelay), int64(r.policy.MaxDelay), r.due, r.ParkID, r.Reason))
}

// reserve runs under the same lock as the claim. Exhaustion after a lost
// final attempt is recorded on the first takeover, before any new send.
func reserve(ctx context.Context, tx *sql.Tx, key Key, policy RetryPolicy, now, epoch int64) error {
	r, err := loadSchedule(ctx, tx, key)
	if err != nil {
		return err
	}
	if !native.Permitted(r.ParkID != 0, uint64(now), uint64(r.due)) {
		if r.ParkID != 0 {
			return ErrParked
		}
		return ErrDeferred
	}
	if r.policy.MaxAttempts == 0 {
		r.policy = policy
	}
	if r.Attempts == math.MaxUint32 || (r.policy.MaxAttempts != 0 && r.Attempts >= r.policy.MaxAttempts) {
		r.ParkID, r.Reason = epoch, "attempt limit reached before takeover"
		if err = r.save(ctx, tx); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return errors.Join(ErrUnknown, err)
		}
		return ErrParked
	}
	r.Attempts++
	return r.save(ctx, tx)
}

// ClaimReady tries a bounded list in caller order. Rotate the list for
// fairness under continuous traffic. An empty result returns sql.ErrNoRows.
func (s *Store) ClaimReady(ctx context.Context, workflows []string, ttl time.Duration, policy RetryPolicy) (Claim, error) {
	for _, w := range workflows {
		c, err := s.ClaimNextWithPolicy(ctx, w, ttl, policy)
		if errors.Is(err, ErrLeased) || errors.Is(err, ErrDeferred) || errors.Is(err, ErrParked) || errors.Is(err, sql.ErrNoRows) {
			continue
		}
		return c, err
	}
	return Claim{}, sql.ErrNoRows
}

// Retry releases a current claim, schedules exponential backoff or parks
// the head at the attempt limit. It requires a nonzero saved policy.
func (s *Store) Retry(ctx context.Context, c Claim, reason string) error {
	return s.failed(ctx, c, reason, false)
}

// Park blocks this workflow at its current occurrence until Requeue.
func (s *Store) Park(ctx context.Context, c Claim, reason string) error {
	return s.failed(ctx, c, reason, true)
}

func (s *Store) failed(ctx context.Context, c Claim, reason string, park bool) error {
	if !valid(reason) {
		return errors.New("executorsql: missing or invalid reason")
	}
	return s.finish(ctx, c, func(tx *sql.Tx, p Pending, now int64) error {
		r, err := loadSchedule(ctx, tx, p.Key())
		if err != nil {
			return err
		}
		if !park && r.policy.MaxAttempts == 0 {
			return errors.New("executorsql: retry requires a policy")
		}
		r.Reason = reason
		if park || r.Attempts >= r.policy.MaxAttempts {
			r.ParkID = c.epoch
		} else {
			delay := int64(r.policy.delay(r.Attempts))
			if delay > math.MaxInt64-now {
				return fmt.Errorf("executorsql: retry deadline overflow for %q", p.Plan.Operation)
			}
			r.due = now + delay
		}
		return r.save(ctx, tx)
	})
}

// ListParked reports durable parking IDs in workflow order.
func (s *Store) ListParked(ctx context.Context) ([]Parked, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT workflow,operation,ordinal,park_id,reason,attempts
        FROM fsm_executor_retry WHERE park_id>0 ORDER BY workflow`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Parked
	for rows.Next() {
		var p Parked
		if err := rows.Scan(&p.Key.Workflow, &p.Key.Operation, &p.Key.Ordinal, &p.ParkID, &p.Reason, &p.Attempts); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Requeue resets the attempt budget for this park, preserving the key and
// policy. This operation cannot advance a cursor or resurrect an old call.
func (s *Store) Requeue(ctx context.Context, p Parked) error {
	if p.ParkID <= 0 {
		return ErrStalePark
	}
	result, err := s.db.ExecContext(ctx, `UPDATE fsm_executor_retry SET park_id=0, attempts=0, due=0, reason=''
      WHERE workflow=$1 AND operation=$2 AND ordinal=$3 AND park_id=$4`, p.Key.Workflow, p.Key.Operation, p.Key.Ordinal, p.ParkID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrStalePark
	}
	return nil
}
