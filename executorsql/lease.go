package executorsql

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"time"

	native "github.com/franchb/lean-go-fsm/executorsql/internal/native"
)

var (
	ErrLeased        = errors.New("executorsql: head already claimed")
	ErrStaleClaim    = errors.New("executorsql: expired or superseded claim")
	ErrLeaseRequired = errors.New("executorsql: workflow requires claimed delivery")
)

// Claim is the right to acknowledge one occurrence until ExpiresAt.
// Keep it intact. The provider key stays the same across replacement claims.
type Claim struct {
	Pending
	key     Key
	epoch   int64
	expires int64
}

func (c Claim) Key() Key             { return c.key }
func (c Claim) ExpiresAt() time.Time { return time.Unix(0, c.expires) }

type lease struct {
	epoch   int64
	expires int64
	key     Key
}

func readLease(ctx context.Context, db queryer, workflow string) (lease, error) {
	var l lease
	l.key.Workflow = workflow
	err := db.QueryRowContext(ctx, `SELECT generation,expires,operation,ordinal
        FROM fsm_executor_leases WHERE workflow=$1`, workflow).Scan(&l.epoch, &l.expires, &l.key.Operation, &l.key.Ordinal)
	if errors.Is(err, sql.ErrNoRows) {
		return lease{}, nil
	}
	return l, err
}

func directAllowed(ctx context.Context, db queryer, w string) error {
	l, err := readLease(ctx, db, w)
	if err != nil {
		return err
	}
	if l.epoch != 0 {
		return ErrLeaseRequired
	}
	return nil
}

func (s *Store) tick() (int64, error) {
	at := s.now()
	if at.Before(time.Unix(0, 0)) || at.After(time.Unix(0, math.MaxInt64)) {
		return 0, errors.New("executorsql: clock outside supported range")
	}
	return at.UnixNano(), nil
}

// ClaimNext leases the oldest pending startup or command call. The first
// successful claim switches this workflow to claimed delivery. Drain any
// in-flight direct workers before opting in. Only ErrLeased indicates that
// another current claim exists. Empty workflows return sql.ErrNoRows.
func (s *Store) ClaimNext(ctx context.Context, w string, ttl time.Duration) (Claim, error) {
	return s.ClaimNextWithPolicy(ctx, w, ttl, RetryPolicy{})
}

// ClaimNextWithPolicy sets the first nonzero policy for the current
// occurrence. Later calls use the stored policy, including across restart.
func (s *Store) ClaimNextWithPolicy(ctx context.Context, w string, ttl time.Duration, policy RetryPolicy) (Claim, error) {
	if !policy.valid() {
		return Claim{}, errors.New("executorsql: invalid retry policy")
	}
	if ttl <= 0 {
		return Claim{}, errors.New("executorsql: expected a positive lease")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Claim{}, err
	}
	defer tx.Rollback()
	if _, _, err = lock(ctx, tx, w); err != nil {
		return Claim{}, err
	}
	p, err := head(ctx, tx, w)
	if err != nil {
		return Claim{}, err
	}
	old, err := readLease(ctx, tx, w)
	if err != nil {
		return Claim{}, err
	}
	now, err := s.tick()
	if err != nil {
		return Claim{}, err
	}
	if !native.Available(uint64(now), uint64(old.expires)) {
		return Claim{}, ErrLeased
	}
	if old.epoch == math.MaxInt64 || now > math.MaxInt64-int64(ttl) {
		return Claim{}, errors.New("executorsql: lease exhausted")
	}
	if err = reserve(ctx, tx, p.Key(), policy, now, old.epoch); err != nil {
		return Claim{}, err
	}
	c := Claim{p, p.Key(), old.epoch + 1, now + int64(ttl)}
	if err = saveLease(ctx, tx, c); err != nil {
		return Claim{}, err
	}
	if err = tx.Commit(); err != nil {
		return Claim{}, errors.Join(ErrUnknown, err)
	}
	return c, nil
}

func saveLease(ctx context.Context, tx *sql.Tx, c Claim) error {
	return oneRow(tx.ExecContext(ctx, `INSERT INTO fsm_executor_leases(workflow,operation,ordinal,generation,expires)
        VALUES($1,$2,$3,$4,$5)
        ON CONFLICT(workflow) DO UPDATE SET operation=excluded.operation,ordinal=excluded.ordinal,
            generation=excluded.generation, expires=excluded.expires`,
		c.key.Workflow, c.key.Operation, c.key.Ordinal, c.epoch, c.expires))
}

func (s *Store) current(ctx context.Context, tx *sql.Tx, c Claim) (Pending, error) {
	if c.epoch <= 0 || c.Pending.Key() != c.key {
		return Pending{}, ErrStaleClaim
	}
	if _, _, err := lock(ctx, tx, c.key.Workflow); err != nil {
		return Pending{}, err
	}
	l, err := readLease(ctx, tx, c.key.Workflow)
	if err != nil {
		return Pending{}, err
	}
	now, err := s.tick()
	if err != nil {
		return Pending{}, err
	}
	if !native.Current(c.key == l.key, uint64(c.epoch), uint64(l.epoch), uint64(now), uint64(l.expires)) {
		return Pending{}, ErrStaleClaim
	}
	p, err := head(ctx, tx, c.key.Workflow)
	if err != nil {
		return Pending{}, err
	}
	if p.Key() != c.key {
		return Pending{}, ErrStaleClaim
	}
	return p, nil
}

// AckClaim checks the lease in the same locked transaction as advancement.
// On a lost reply reload Head and reconcile. Do not assume a provider failed.
func (s *Store) AckClaim(ctx context.Context, c Claim) error {
	return s.finish(ctx, c, func(tx *sql.Tx, p Pending, _ int64) error {
		if err := advanceHead(ctx, tx, p); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM fsm_executor_retry WHERE workflow=$1", c.key.Workflow)
		return err
	})
}

func (s *Store) finish(ctx context.Context, c Claim, apply func(*sql.Tx, Pending, int64) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	p, err := s.current(ctx, tx, c)
	if err != nil {
		return err
	}
	now, err := s.tick()
	if err != nil {
		return err
	}
	if now >= c.expires {
		return ErrStaleClaim
	}
	if err = apply(tx, p, now); err != nil {
		return err
	}
	if err = oneRow(tx.ExecContext(ctx, "UPDATE fsm_executor_leases SET expires=0 WHERE workflow=$1", c.key.Workflow)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return errors.Join(ErrUnknown, err)
	}
	return nil
}
