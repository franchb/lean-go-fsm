// Package pgworkflow stores per-run FIFO commands, opaque snapshots, receipts
// and ordered effect intents in PostgreSQL. The caller supplies a database/sql
// driver and deterministic dispatch. Use one schema per workflow model.
package pgworkflow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/franchb/lean-go-fsm/internal/alarm"
	"github.com/franchb/lean-go-fsm/internal/commandblock"
	"github.com/franchb/lean-go-fsm/internal/journal"
	"github.com/franchb/lean-go-fsm/internal/turn"
)

// Install creates the tables in the current search path.
func Install(ctx context.Context, db *sql.DB) error {
	_, err := db.ExecContext(ctx, `
 CREATE TABLE IF NOT EXISTS fsm_runs(
 id text PRIMARY KEY CHECK(id<>''), version bigint NOT NULL DEFAULT 0, snapshot bytea NOT NULL);
 CREATE TABLE IF NOT EXISTS fsm_commands(
 run text REFERENCES fsm_runs(id), seq bigint NOT NULL, id text CHECK(id<>''), input text NOT NULL,
 version bigint, accepted boolean, reason text NOT NULL DEFAULT '',
 PRIMARY KEY(run,id), UNIQUE(run,seq), UNIQUE(run,version),
 CHECK((version IS NULL)=(accepted IS NULL)), CHECK(reason='' OR accepted IS FALSE));
 ALTER TABLE fsm_commands ADD COLUMN IF NOT EXISTS reply text NOT NULL DEFAULT '';
 CREATE TABLE IF NOT EXISTS fsm_blocked_commands(
 run text PRIMARY KEY, command_id text NOT NULL, seq bigint NOT NULL, reason text NOT NULL CHECK(reason<>''),
 FOREIGN KEY(run,command_id) REFERENCES fsm_commands(run,id));
 CREATE INDEX IF NOT EXISTS fsm_pending ON fsm_commands(run,seq) WHERE version IS NULL;
 CREATE TABLE IF NOT EXISTS fsm_turns(ticket bigserial PRIMARY KEY, run text UNIQUE NOT NULL REFERENCES fsm_runs(id));
 INSERT INTO fsm_turns(run)
 SELECT DISTINCT run FROM fsm_commands c WHERE version IS NULL
 AND NOT EXISTS (SELECT 1 FROM fsm_turns t WHERE t.run=c.run)
 ORDER BY run ON CONFLICT(run) DO NOTHING;
 CREATE TABLE IF NOT EXISTS fsm_effects(
 run text REFERENCES fsm_runs(id), version bigint, idx integer, kind text NOT NULL, payload bytea NOT NULL,
 token bigint NOT NULL DEFAULT 0, expires timestamptz,
 PRIMARY KEY(run,version,idx));`+alarm.Schema+journal.Schema+turn.TimerSchema+commandblock.RetrySchema+turn.PostgresEffects+turn.ArchiveSchema)
	return err
}

// Create reserves a fresh instance ID. Persist any startup effects with it.
func Create(ctx context.Context, db *sql.DB, id string, initial []byte, startup ...Effect) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "INSERT INTO fsm_runs(id,snapshot) VALUES($1,$2)", id, initial); err != nil {
		return err
	}
	if err := journal.Start(ctx, tx, id, initial); err != nil {
		return err
	}
	if err := enqueue(ctx, tx, id, 0, startup); err != nil {
		return err
	}
	return tx.Commit()
}

type Receipt struct {
	Run, ID, Input      string
	Sequence, Version   int64
	Committed, Accepted bool
	Reason              string
	Reply               string // Versioned response bytes as UTF-8 text.
}

var (
	ErrReuse = errors.New("command ID reused with different input")
	ErrBusy  = errors.New("pending instances busy")
)

const columns = "run,id,input,seq,COALESCE(version,0),version IS NOT NULL,COALESCE(accepted,false),reason,reply"

func read(row *sql.Row) (Receipt, error) {
	var r Receipt
	err := row.Scan(&r.Run, &r.ID, &r.Input, &r.Sequence, &r.Version, &r.Committed, &r.Accepted, &r.Reason, &r.Reply)
	return r, err
}

// Lookup returns sql.ErrNoRows for an unknown command. Check Committed before Accepted.
func Lookup(ctx context.Context, db *sql.DB, run, id string) (Receipt, error) {
	return read(db.QueryRowContext(ctx, "SELECT "+columns+" FROM fsm_commands WHERE run=$1 AND id=$2", run, id))
}

// Admit serializes sequence assignment and returns the original receipt on retry.
func Admit(ctx context.Context, db *sql.DB, run, id, input string) (Receipt, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, err
	}
	defer tx.Rollback()
	var lock int
	if err := tx.QueryRowContext(ctx, "SELECT 1 FROM fsm_runs WHERE id=$1 FOR UPDATE", run).Scan(&lock); err != nil {
		return Receipt{}, err
	}
	r, err := read(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM fsm_commands WHERE run=$1 AND id=$2", run, id))
	if errors.Is(err, sql.ErrNoRows) {
		r = Receipt{Run: run, ID: id, Input: input}
		r.Sequence, err = turn.Postgres.Append(ctx, tx, run, id, input, true)
	}
	if err != nil {
		return Receipt{}, err
	}
	if r.Input != input {
		return Receipt{}, ErrReuse
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, err
	}
	return r, nil
}

type Effect struct {
	Kind    string
	Payload []byte
}

// TimerChange updates a named timer in the same transaction as the decision.
type TimerChange = alarm.Change

type Decision struct {
	Snapshot    []byte
	Accepted    bool
	Reason      string
	Reply       string
	Effects     []Effect
	Timers      []TimerChange
	TimerOwners []string // All live activation keys after this decision.
}

func enqueue(ctx context.Context, tx *sql.Tx, run string, v int64, effects []Effect) error {
	for i, e := range effects {
		if _, err := tx.ExecContext(ctx, "INSERT INTO fsm_effects(run,version,idx,kind,payload) VALUES($1,$2,$3,$4,$5)", run, v, i, e.Kind, e.Payload); err != nil {
			return err
		}
	}
	if len(effects) > 0 {
		return turn.EnqueueEffects(ctx, tx, run)
	}
	return nil
}

const eligible = `FROM fsm_runs r JOIN fsm_turns t ON t.run=r.id WHERE EXISTS
 (SELECT 1 FROM fsm_commands c WHERE c.run=r.id AND c.version IS NULL)
 AND NOT EXISTS (SELECT 1 FROM fsm_blocked_commands b WHERE b.run=r.id)`

// lockHead distinguishes an idle queue from contention over eligible runs.
func lockHead(ctx context.Context, tx *sql.Tx) (Receipt, int64, []byte, error) {
	var run string
	var raw []byte
	var v int64
	err := tx.QueryRowContext(ctx, "SELECT id,version,snapshot "+eligible+" ORDER BY t.ticket LIMIT 1 FOR UPDATE OF r SKIP LOCKED").Scan(&run, &v, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		var pending bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 "+eligible+")").Scan(&pending); err != nil {
			return Receipt{}, 0, nil, err
		}
		if pending {
			return Receipt{}, 0, nil, ErrBusy
		}
		return Receipt{}, 0, nil, sql.ErrNoRows
	}
	if err != nil {
		return Receipt{}, 0, nil, err
	}
	// A competing worker may have blocked the run between the selection
	// statement's snapshot and our row lock. Recheck under the lock.
	r, err := read(tx.QueryRowContext(ctx, "SELECT "+columns+` FROM fsm_commands WHERE run=$1 AND version IS NULL
		AND NOT EXISTS (SELECT 1 FROM fsm_blocked_commands WHERE run=$1)
		ORDER BY seq LIMIT 1`, run))
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, 0, nil, ErrBusy
	}
	return r, v, raw, err
}

// ConsumeAny locks a run before selecting its FIFO head in a fresh statement.
// The callback must be pure. A failed transaction can retry it. ErrBusy means
// eligible work was observed but no run was selected.
func ConsumeAny(ctx context.Context, db *sql.DB, step func([]byte, string) (Decision, error)) (Receipt, bool, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, false, err
	}
	defer tx.Rollback()
	r, v, raw, err := lockHead(ctx, tx)
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, err
	}
	run := r.Run
	d, err := step(raw, r.Input)
	if err != nil {
		notice, err := commandblock.Failure(ctx, tx, turn.Postgres, run, r.ID, r.Sequence, err)
		if err != nil {
			return Receipt{}, false, err
		}
		if err := tx.Commit(); err != nil {
			return Receipt{}, false, err
		}
		return Receipt{}, false, notice
	}
	r, err = commitDecision(ctx, tx, r, v, d)
	return r, err == nil, err
}

func commitDecision(ctx context.Context, tx *sql.Tx, r Receipt, v int64, d Decision) (Receipt, error) {
	if v == 1<<63-1 {
		return Receipt{}, fmt.Errorf("version exhausted for %s", r.Run)
	}
	r.Committed, r.Accepted, r.Version, r.Reason, r.Reply = true, d.Accepted, v+1, d.Reason, d.Reply
	if err := saveDecision(ctx, tx, r, d); err != nil {
		return Receipt{}, err
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, err
	}
	return r, nil
}

// saveDecision rotates the turn in the same transaction as every business write.
func saveDecision(ctx context.Context, tx *sql.Tx, r Receipt, d Decision) error {
	run := r.Run
	if _, err := tx.ExecContext(ctx, "UPDATE fsm_runs SET version=$2,snapshot=$3 WHERE id=$1", run, r.Version, d.Snapshot); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE fsm_commands SET version=$3,accepted=$4,reason=$5,reply=$6 WHERE run=$1 AND id=$2", run, r.ID, r.Version, r.Accepted, r.Reason, r.Reply); err != nil {
		return err
	}
	if err := alarm.Apply(ctx, tx, run, r.Version, d.Timers, d.TimerOwners); err != nil {
		return err
	}
	if err := commandblock.Clear(ctx, tx, run, r.ID); err != nil {
		return err
	}
	if err := turn.Postgres.Advance(ctx, tx, run); err != nil {
		return err
	}
	if err := journal.Append(ctx, tx, run, journal.Entry[Decision]{Version: r.Version, Sequence: r.Sequence, ID: r.ID, Input: r.Input, Decision: d}); err != nil {
		return err
	}
	return enqueue(ctx, tx, run, r.Version, d.Effects)
}
