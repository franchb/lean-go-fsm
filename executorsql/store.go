// Package executorsql commits generated FSM decisions and per-revision
// delivery plans on SQLite and PostgreSQL. The application owns the DB,
// command encoding, transaction-bound handlers and idempotent providers.
package executorsql

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrConflict = errors.New("executorsql: operation reused with different input")
	ErrUnknown  = errors.New("executorsql: uncertain commit, reconcile by operation")
	ErrNotHead  = errors.New("executorsql: acknowledgment does not match the pending head")
)

// Store is safe to share. Use one authoritative database for each workflow.
type Store struct {
	db  *sql.DB
	now func() time.Time
}

// Open installs the tables. The caller retains ownership of db.
func Open(ctx context.Context, db *sql.DB) (*Store, error) {
	return OpenWithClock(ctx, db, time.Now)
}

// OpenWithClock uses a shared authoritative clock for all lease decisions.
// Sample time inside the serialized transaction, after taking its lock.
func OpenWithClock(ctx context.Context, db *sql.DB, now func() time.Time) (*Store, error) {
	if now == nil {
		return nil, errors.New("executorsql: nil clock")
	}
	if db == nil {
		return nil, errors.New("executorsql: nil database")
	}
	for _, ddl := range []string{
		`CREATE TABLE IF NOT EXISTS fsm_executor_runs (
            workflow TEXT PRIMARY KEY NOT NULL, state TEXT NOT NULL,
            revision BIGINT NOT NULL CHECK(revision>=0))`,
		`CREATE TABLE IF NOT EXISTS fsm_executor_retry (
            workflow TEXT PRIMARY KEY NOT NULL REFERENCES fsm_executor_runs(workflow),
            operation TEXT NOT NULL, ordinal BIGINT NOT NULL CHECK(ordinal>=0),
            attempts BIGINT NOT NULL CHECK(attempts>=0), cap BIGINT NOT NULL CHECK(cap>=0),
            initial_delay BIGINT NOT NULL, max_delay BIGINT NOT NULL,
            due BIGINT NOT NULL CHECK(due>=0), park_id BIGINT NOT NULL CHECK(park_id>=0),
            reason TEXT NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS fsm_executor_leases (
            workflow TEXT PRIMARY KEY NOT NULL REFERENCES fsm_executor_runs(workflow),
            operation TEXT NOT NULL, ordinal BIGINT NOT NULL CHECK(ordinal>=0),
            generation BIGINT NOT NULL CHECK(generation>0), expires BIGINT NOT NULL CHECK(expires>=0))`,
		`CREATE TABLE IF NOT EXISTS fsm_executor_startup (
            workflow TEXT PRIMARY KEY NOT NULL REFERENCES fsm_executor_runs(workflow),
            actions BYTEA NOT NULL, payload BYTEA,
            done BIGINT NOT NULL DEFAULT 0, total BIGINT NOT NULL,
            CHECK(done>=0 AND done<=total))`,
		`CREATE TABLE IF NOT EXISTS fsm_executor_clocks (
            workflow TEXT PRIMARY KEY NOT NULL REFERENCES fsm_executor_runs(workflow),
            model TEXT NOT NULL, revision BIGINT NOT NULL CHECK(revision>=0), snapshot BYTEA NOT NULL)`,
		`CREATE TABLE IF NOT EXISTS fsm_executor_due (
            workflow TEXT NOT NULL REFERENCES fsm_executor_clocks(workflow),
            event TEXT NOT NULL, due BIGINT NOT NULL, token BYTEA NOT NULL,
            PRIMARY KEY(workflow,event))`,
		`CREATE INDEX IF NOT EXISTS fsm_executor_due_order ON fsm_executor_due(due,workflow,event)`,
		`CREATE TABLE IF NOT EXISTS fsm_executor_log (
            workflow TEXT NOT NULL REFERENCES fsm_executor_runs(workflow),
            operation TEXT NOT NULL, revision BIGINT NOT NULL CHECK(revision>0),
            receipt BYTEA NOT NULL, payload BYTEA,
            done BIGINT NOT NULL DEFAULT 0, total BIGINT NOT NULL,
            PRIMARY KEY(workflow, operation), UNIQUE(workflow, revision),
            CHECK(done>=0 AND done<=total))`,
		`CREATE TABLE IF NOT EXISTS fsm_executor_rejections (
            workflow TEXT NOT NULL REFERENCES fsm_executor_runs(workflow), operation TEXT NOT NULL,
            event TEXT NOT NULL, input BYTEA, state TEXT NOT NULL, revision BIGINT NOT NULL CHECK(revision>=0),
            reason TEXT NOT NULL, PRIMARY KEY(workflow,operation))`,
		`CREATE INDEX IF NOT EXISTS fsm_executor_pending ON fsm_executor_log(workflow,revision) WHERE done<total`,
	} {
		if _, err := db.ExecContext(ctx, ddl); err != nil {
			return nil, err
		}
	}
	return &Store{db: db, now: now}, nil
}

func valid(s string) bool { return s != "" && utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

// Create registers an already initialized workflow. State is the qualified
// constructor name returned by State.String(). Use CreateOrRestore to stage entries.
func (s *Store) Create(ctx context.Context, workflow, state string) error {
	if !valid(workflow) || !valid(state) {
		return errors.New("executorsql: invalid workflow or state")
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO fsm_executor_runs(workflow,state,revision) VALUES($1,$2,0)", workflow, state)
	return err
}

// Request uses the qualified event name and a canonical encoding of all arguments.
type Request struct {
	Workflow, Operation, Event string
	Input                      []byte
}

// Receipt has the layout of a generated CommandReceipt. Its last ExternalCount
// actions form the immutable plan. Only the acknowledged cursor may change.
type Receipt struct {
	Workflow, Operation, Event string
	Input                      []byte
	Revision                   uint64
	Before, State, Result      string
	Actions                    []string
	ExternalCount              int
}

// Proposal carries a fresh decision plus optional immutable application data,
// such as the serialized named effect plan. A nil Receipt means disabled.
type Proposal struct {
	Receipt *Receipt
	Payload []byte
}

// Stage must call the generated StageCommand with CanStage true. Use tx for
// every local effect. Do not commit, roll back, or invoke providers here.
type Stage func(tx *sql.Tx, state string, next uint64) (Proposal, error)

// Result returns an original decision or final rejection on replay. A
// disabled command left open for retry has neither.
type Result struct {
	Rejection *Rejection
	Receipt   *Receipt
	Replay    bool
}

func (r Receipt) matches(q Request) bool {
	return r.Workflow == q.Workflow && r.Operation == q.Operation && r.Event == q.Event && bytes.Equal(r.Input, q.Input)
}

func (r Receipt) validate() error {
	if !valid(r.Workflow) || !valid(r.Operation) || !valid(r.Before) || !valid(r.State) || !valid(r.Event) ||
		r.Revision == 0 || r.ExternalCount < 0 || r.ExternalCount > len(r.Actions) || !utf8.ValidString(r.Result) {
		return errors.New("executorsql: invalid receipt")
	}
	for _, a := range r.Actions {
		if !valid(a) {
			return errors.New("executorsql: invalid action")
		}
	}
	return nil
}

type queryer interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func read(row *sql.Row) (Receipt, error) {
	var raw []byte
	if err := row.Scan(&raw); err != nil {
		return Receipt{}, err
	}
	var r Receipt
	if err := json.Unmarshal(raw, &r); err != nil {
		return Receipt{}, err
	}
	return r, r.validate()
}

func lookup(ctx context.Context, db queryer, w, op string) (Receipt, error) {
	return read(db.QueryRowContext(ctx, "SELECT receipt FROM fsm_executor_log WHERE workflow=$1 AND operation=$2", w, op))
}

// Lookup and Revision return sql.ErrNoRows for missing decisions.
func (s *Store) Lookup(ctx context.Context, workflow, operation string) (Receipt, error) {
	return lookup(ctx, s.db, workflow, operation)
}

func (s *Store) Revision(ctx context.Context, workflow string, revision uint64) (Receipt, error) {
	if revision > math.MaxInt64 {
		return Receipt{}, sql.ErrNoRows
	}
	return read(s.db.QueryRowContext(ctx, "SELECT receipt FROM fsm_executor_log WHERE workflow=$1 AND revision=$2", workflow, revision))
}

// lock serializes writers before any read. A no-op UPDATE obtains a SQLite
// writer lock or PostgreSQL row lock even when the next command is a replay.
func lock(ctx context.Context, tx *sql.Tx, w string) (string, uint64, error) {
	var state string
	var rev uint64
	err := tx.QueryRowContext(ctx, "UPDATE fsm_executor_runs SET revision=revision WHERE workflow=$1 RETURNING state, revision", w).Scan(&state, &rev)
	return state, rev, err
}

// Execute runs stage only for a fresh operation. On an uncertain commit,
// repeat the same request. The next locked read resolves whether it committed.
func (s *Store) Execute(ctx context.Context, q Request, stage Stage) (Result, error) {
	return s.ExecuteWithPolicy(ctx, q, stage, nil)
}

// ExecuteWithPolicy evaluates policy only for a fresh, disabled command.
// A final rejection occupies the same logical operation slot as a decision.
func (s *Store) ExecuteWithPolicy(ctx context.Context, q Request, stage Stage, policy RejectionPolicy) (Result, error) {
	return s.execute(ctx, q, stage, policy, "")
}

func (s *Store) execute(ctx context.Context, q Request, stage Stage, policy RejectionPolicy, model string) (Result, error) {
	if !valid(q.Workflow) || !valid(q.Operation) || !valid(q.Event) || stage == nil {
		return Result{}, errors.New("executorsql: invalid command")
	}
	q.Input = bytes.Clone(q.Input)
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Result{}, err
	}
	defer tx.Rollback()
	state, rev, err := lock(ctx, tx, q.Workflow)
	if err != nil {
		return Result{}, err
	}
	if err := checkTimedModel(ctx, tx, q.Workflow, model); err != nil {
		return Result{}, err
	}
	if err := checkStartupID(ctx, tx, q); err != nil {
		return Result{}, err
	}
	if out, err := replay(ctx, tx, q); err != nil || out.Replay {
		return out, err
	}
	if rev == math.MaxInt64 {
		return Result{}, errors.New("executorsql: revision exhausted")
	}
	if policy != nil {
		if _, err = tx.ExecContext(ctx, "SAVEPOINT executor_stage"); err != nil {
			return Result{}, err
		}
	}
	p, err := stage(tx, state, rev+1)
	if err != nil {
		return Result{}, err
	}
	if p.Receipt == nil {
		return finalize(ctx, tx, q, state, rev, policy)
	}
	if err := persist(ctx, tx, q, p, state, rev+1); err != nil {
		return Result{}, err
	}
	if err := tx.Commit(); err != nil {
		return Result{}, errors.Join(ErrUnknown, err)
	}
	return Result{Receipt: p.Receipt}, nil
}

func persist(ctx context.Context, tx *sql.Tx, q Request, p Proposal, state string, revision uint64) error {
	r := p.Receipt
	if !r.matches(q) || r.Before != state || r.Revision != revision {
		return ErrConflict
	}
	if err := r.validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO fsm_executor_log(workflow,operation,revision,receipt,payload,total)
        VALUES($1,$2,$3,$4,$5,$6)`, q.Workflow, q.Operation, revision, raw, p.Payload, r.ExternalCount); err != nil {
		return err
	}
	return oneRow(tx.ExecContext(ctx, "UPDATE fsm_executor_runs SET state=$1,revision=$2 WHERE workflow=$3 AND revision=$4", r.State, revision, q.Workflow, revision-1))
}

func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("executorsql: expected one update, got %d", n)
	}
	return nil
}
