// Package pgworkflow stores per-run FIFO commands, opaque snapshots, receipts
// and ordered effect intents in PostgreSQL. The caller supplies a database/sql
// driver and deterministic dispatch. Use one schema per workflow model.
package pgworkflow

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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
 CREATE INDEX IF NOT EXISTS fsm_pending ON fsm_commands(run,seq) WHERE version IS NULL;
 CREATE TABLE IF NOT EXISTS fsm_effects(
 run text REFERENCES fsm_runs(id), version bigint, idx integer, kind text NOT NULL, payload bytea NOT NULL,
 token bigint NOT NULL DEFAULT 0, expires timestamptz,
 PRIMARY KEY(run,version,idx));`)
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
		r, err = read(tx.QueryRowContext(ctx, `INSERT INTO fsm_commands(run,id,input,seq)
 SELECT $1,$2,$3,COALESCE(MAX(seq),0)+1 FROM fsm_commands WHERE run=$1 RETURNING `+columns, run, id, input))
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
type Decision struct {
	Snapshot []byte
	Accepted bool
	Reason   string
	Reply    string
	Effects  []Effect
}

func enqueue(ctx context.Context, tx *sql.Tx, run string, v int64, effects []Effect) error {
	for i, e := range effects {
		if _, err := tx.ExecContext(ctx, "INSERT INTO fsm_effects(run,version,idx,kind,payload) VALUES($1,$2,$3,$4,$5)", run, v, i, e.Kind, e.Payload); err != nil {
			return err
		}
	}
	return nil
}

// ConsumeAny locks a run before selecting its FIFO head in a fresh statement.
// The callback must be pure. A failed transaction can retry it. ErrBusy means
// pending work was observed but no run was selected.
func ConsumeAny(ctx context.Context, db *sql.DB, step func([]byte, string) (Decision, error)) (Receipt, bool, error) {
	tx, err := db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelReadCommitted})
	if err != nil {
		return Receipt{}, false, err
	}
	defer tx.Rollback()
	var run string
	var raw []byte
	var v int64
	err = tx.QueryRowContext(ctx, `SELECT id,version,snapshot FROM fsm_runs r WHERE EXISTS
 (SELECT 1 FROM fsm_commands c WHERE c.run=r.id AND c.version IS NULL)
 ORDER BY id LIMIT 1 FOR UPDATE OF r SKIP LOCKED`).Scan(&run, &v, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		var pending bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM fsm_commands WHERE version IS NULL)").Scan(&pending); err != nil {
			return Receipt{}, false, err
		}
		if pending {
			return Receipt{}, false, ErrBusy
		}
		return Receipt{}, false, nil
	}
	if err != nil {
		return Receipt{}, false, err
	}
	r, err := read(tx.QueryRowContext(ctx, "SELECT "+columns+" FROM fsm_commands WHERE run=$1 AND version IS NULL ORDER BY seq LIMIT 1", run))
	if errors.Is(err, sql.ErrNoRows) {
		return Receipt{}, false, ErrBusy
	}
	if err != nil {
		return Receipt{}, false, err
	}
	d, err := step(raw, r.Input)
	if err != nil {
		return Receipt{}, false, err
	}
	if v == 1<<63-1 {
		return Receipt{}, false, fmt.Errorf("version exhausted for %s", run)
	}
	r.Committed, r.Accepted, r.Version, r.Reason, r.Reply = true, d.Accepted, v+1, d.Reason, d.Reply
	if _, err := tx.ExecContext(ctx, "UPDATE fsm_runs SET version=$2,snapshot=$3 WHERE id=$1", run, r.Version, d.Snapshot); err != nil {
		return Receipt{}, false, err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE fsm_commands SET version=$3,accepted=$4,reason=$5,reply=$6 WHERE run=$1 AND id=$2", run, r.ID, r.Version, r.Accepted, r.Reason, r.Reply); err != nil {
		return Receipt{}, false, err
	}
	if err := enqueue(ctx, tx, run, r.Version, d.Effects); err != nil {
		return Receipt{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return Receipt{}, false, err
	}
	return r, true, nil
}
