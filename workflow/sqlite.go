package workflow

import (
	"context"
	"database/sql"
	"errors"
	"github.com/franchb/lean-go-fsm/internal/alarm"
	"github.com/franchb/lean-go-fsm/internal/journal"
	q "github.com/franchb/lean-go-fsm/sqliteoutbox"
	"time"
)

type sqlite struct{ queue *q.Queue[[]byte] }

// SQLite opens a dedicated database with immediate write transactions.
func SQLite(ctx context.Context, path string) (Store, error) {
	db, err := q.Open(path, "fsm_runs", func(_ string, raw []byte) ([]byte, error) { return raw, nil }, q.Options{})
	if err != nil {
		return nil, err
	}
	_, err = db.DB().ExecContext(ctx, "CREATE TABLE IF NOT EXISTS fsm_runs(id TEXT PRIMARY KEY CHECK(id<>''),version INTEGER NOT NULL DEFAULT 0, snapshot BLOB NOT NULL);"+alarm.Schema+journal.Schema)
	if err != nil {
		db.Close()
		return nil, err
	}
	return sqlite{db}, nil
}
func (s sqlite) Close() error { return s.queue.Close() }

func (s sqlite) enqueue(ctx context.Context, tx *sql.Tx, run string, v int64, effects []Effect) error {
	batch := make([]q.Effect, len(effects))
	for i, e := range effects {
		batch[i] = q.Effect(e)
	}
	return s.queue.Enqueue(ctx, tx, run, v, batch)
}
func (s sqlite) Create(ctx context.Context, id string, raw []byte, start ...Effect) error {
	return s.queue.Transaction(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "INSERT INTO fsm_runs(id,snapshot) VALUES(?,?)", id, raw); err != nil {
			return err
		}
		if err := journal.Start(ctx, tx, id, raw); err != nil {
			return err
		}
		return s.enqueue(ctx, tx, id, 0, start)
	})
}

const readRun = "SELECT version,snapshot FROM fsm_runs WHERE id=?"

func (s sqlite) Load(ctx context.Context, id string) (int64, []byte, error) {
	var v int64
	var raw []byte
	err := s.queue.DB().QueryRowContext(ctx, readRun, id).Scan(&v, &raw)
	return v, raw, err
}
func receipt(a q.Admission) Receipt {
	return Receipt{Run: a.InstanceID, ID: a.CommandID, Input: a.Input, Sequence: a.Sequence, Version: a.Version, Committed: a.Committed, Accepted: a.Outcome == q.OutcomeAccepted, Reason: a.Reason, Reply: a.Reply}
}
func (s sqlite) Admit(ctx context.Context, run, id, in string) (Receipt, error) {
	a, err := s.queue.Admit(ctx, run, id, in)
	if errors.Is(err, q.ErrCommandReuse) {
		return Receipt{}, ErrReuse
	}
	return receipt(a), err
}
func (s sqlite) Lookup(ctx context.Context, run, id string) (Receipt, error) {
	a, found, err := s.queue.LookupCommand(ctx, run, id)
	if err == nil && !found {
		err = sql.ErrNoRows
	}
	return receipt(a), err
}
func (s sqlite) ConsumeAny(ctx context.Context, step Step) (Receipt, bool, error) {
	a, ok, err := s.queue.ConsumeAny(ctx, func(tx *sql.Tx, a q.Admission) (q.CommandDecision, error) {
		return s.apply(ctx, tx, a, func(_ int64, raw []byte, input string) (Decision, error) { return step(raw, input) })
	})
	if busy(err) {
		return Receipt{}, false, ErrBusy
	}
	return receipt(a), ok, err
}
func (s sqlite) ClaimNext(ctx context.Context, d time.Duration) (Claim, bool, error) {
	l, ok, err := s.queue.LeaseNext(ctx, d)
	if errors.Is(err, q.ErrDeliveryInFlight) {
		return Claim{}, false, nil
	}
	if !ok {
		return Claim{}, false, err
	}
	return Claim{l.ID.InstanceID, l.ID.Version, l.ID.Index, Effect{Kind: l.Kind, Payload: l.Data}, l}, true, nil
}
func (s sqlite) Ack(ctx context.Context, c Claim) (bool, error) {
	l, ok := c.lease.(q.Lease[[]byte])
	if !ok || c.Run != l.ID.InstanceID || c.Version != l.ID.Version || c.Index != l.ID.Index {
		return false, nil
	}
	err := s.queue.Acknowledge(ctx, l)
	if errors.Is(err, q.ErrStaleClaim) {
		return false, nil
	}
	return err == nil, err
}

func (s sqlite) apply(ctx context.Context, tx *sql.Tx, a q.Admission, step func(int64, []byte, string) (Decision, error)) (q.CommandDecision, error) {
	var v int64
	var raw []byte
	if err := tx.QueryRowContext(ctx, readRun, a.InstanceID).Scan(&v, &raw); err != nil {
		return q.CommandDecision{}, err
	}
	if v == 1<<63-1 {
		return q.CommandDecision{}, errors.New("version exhausted")
	}
	d, err := step(v, raw, a.Input)
	if err != nil {
		return q.CommandDecision{}, err
	}
	v++
	if _, err := tx.ExecContext(ctx, "UPDATE fsm_runs SET version=?,snapshot=? WHERE id=?", v, d.Snapshot, a.InstanceID); err != nil {
		return q.CommandDecision{}, err
	}
	if err := alarm.Apply(ctx, tx, a.InstanceID, v, d.Timers, d.TimerOwners); err != nil {
		return q.CommandDecision{}, err
	}
	if err := journal.Append(ctx, tx, a.InstanceID, HistoryEntry{Version: v, Sequence: a.Sequence, ID: a.CommandID, Input: a.Input, Decision: d}); err != nil {
		return q.CommandDecision{}, err
	}
	return q.CommandDecision{Version: v, Accepted: d.Accepted, Reason: d.Reason, Reply: d.Reply}, s.enqueue(ctx, tx, a.InstanceID, v, d.Effects)
}
