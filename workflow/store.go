// Package workflow runs the same deterministic command handler over a
// SQLite file or a PostgreSQL schema. Use one store per workflow model.
package workflow

import (
	"context"
	"database/sql"
	pg "github.com/franchb/lean-go-fsm/pgworkflow"
	"time"
)

type (
	Receipt  = pg.Receipt
	Effect   = pg.Effect
	Decision = pg.Decision
	// Step returns the entire new snapshot and its ordered effects. It may be retried.
	Step = func(snapshot []byte, input string) (Decision, error)
)

// ErrBusy distinguishes contention from an empty command queue.
var ErrBusy = pg.ErrBusy

// ErrReuse identifies conflicting inputs for the same command ID in a run.
var ErrReuse = pg.ErrReuse

// Claim belongs to the store that issued it. The external idempotency key is
// (Run,Version,Index). Keep the claim intact until Ack returns.
type Claim struct {
	Run     string
	Version int64
	Index   int
	Effect
	lease any
}

// Store serializes commands per run. Load and Lookup return sql.ErrNoRows
// for missing records. A false claim indicates no immediately available head.
// Ack returns false for an expired or superseded lease.
type Store interface {
	Create(context.Context, string, []byte, ...Effect) error
	Load(context.Context, string) (int64, []byte, error)
	Admit(context.Context, string, string, string) (Receipt, error)
	Lookup(context.Context, string, string) (Receipt, error)
	// ConsumeAny skips blocked runs. ErrBlocked means a new block was saved.
	ConsumeAny(context.Context, Step) (Receipt, bool, error)
	// ListBlocked returns pending blocked heads ordered by run.
	ListBlocked(context.Context) ([]BlockedCommand, error)
	// RetryBlocked releases the specified run and command without dispatching.
	// It returns false if that command is not currently blocked.
	RetryBlocked(ctx context.Context, run, id string) (bool, error)
	ClaimNext(context.Context, time.Duration) (Claim, bool, error)
	Ack(context.Context, Claim) (bool, error)
	Close() error
}

type postgres struct{ *sql.DB }

// Postgres installs the schema and takes ownership of db on success.
func Postgres(ctx context.Context, db *sql.DB) (Store, error) {
	if err := pg.Install(ctx, db); err != nil {
		return nil, err
	}
	return postgres{db}, nil
}
func (p postgres) Create(ctx context.Context, id string, raw []byte, start ...Effect) error {
	return pg.Create(ctx, p.DB, id, raw, start...)
}
func (p postgres) Load(ctx context.Context, id string) (int64, []byte, error) {
	return pg.Load(ctx, p.DB, id)
}
func (p postgres) Admit(ctx context.Context, run, id, in string) (Receipt, error) {
	return pg.Admit(ctx, p.DB, run, id, in)
}
func (p postgres) Lookup(ctx context.Context, run, id string) (Receipt, error) {
	return pg.Lookup(ctx, p.DB, run, id)
}
func (p postgres) ConsumeAny(ctx context.Context, step Step) (Receipt, bool, error) {
	return pg.ConsumeAny(ctx, p.DB, step)
}

type pgLease struct {
	db    *sql.DB
	claim pg.Claim
}

func (p postgres) ClaimNext(ctx context.Context, d time.Duration) (Claim, bool, error) {
	c, ok, err := pg.ClaimNext(ctx, p.DB, d)
	if !ok {
		return Claim{}, false, err
	}
	return Claim{c.Run, c.Version, c.Index, c.Effect, pgLease{p.DB, c}}, true, nil
}
func (p postgres) Ack(ctx context.Context, c Claim) (bool, error) {
	l, ok := c.lease.(pgLease)
	if !ok || l.db != p.DB || c.Run != l.claim.Run || c.Version != l.claim.Version || c.Index != l.claim.Index {
		return false, nil
	}
	return pg.Ack(ctx, p.DB, l.claim)
}
