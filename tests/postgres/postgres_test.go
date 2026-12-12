package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	m "github.com/franchb/lean-go-fsm/examples/connection/machine"
	pg "github.com/franchb/lean-go-fsm/pgworkflow"
	q "github.com/franchb/lean-go-fsm/sqliteoutbox"
	_ "github.com/lib/pq"
)

func step(raw []byte, input string) (pg.Decision, error) {
	var state m.State
	if err := json.Unmarshal(raw, &state); err != nil {
		return pg.Decision{}, err
	}
	for _, e := range []m.Event{m.EventConnect(), m.EventReady(), m.EventRestartHandshake()} {
		if input != e.String() {
			continue
		}
		next, actions := m.Step(state, e)
		snapshot, err := json.Marshal(next)
		d := pg.Decision{Snapshot: snapshot, Accepted: m.Enabled(state, e)}
		if !d.Accepted {
			d.Reason = "unavailable"
		}
		for _, a := range actions {
			d.Effects = append(d.Effects, pg.Effect{Kind: a.String(), Payload: []byte(input)})
		}
		return d, err
	}
	return pg.Decision{}, errors.New("unrecognized command")
}

func open(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("FSM_POSTGRES_DSN")
	if !strings.HasPrefix(dsn, "host=/tmp/lean-go-fsm-pg.") {
		t.Fatal("use bash tests/postgres/verify.sh with a private cluster")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func TestPostgres(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db := open(t)
	if err := pg.Install(ctx, db); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m.Initial())
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		if err := pg.Create(ctx, db, id, raw); err != nil {
			t.Fatal(err)
		}
	}
	events := []m.Event{m.EventReady(), m.EventConnect(), m.EventReady(), m.EventRestartHandshake()}
	for i, e := range events {
		r, err := pg.Admit(ctx, db, "a", fmt.Sprint(i), e.String())
		if err != nil || r.Sequence != int64(i+1) || r.Committed {
			t.Fatal(r, err)
		}
	}
	if _, err := pg.Admit(ctx, db, "b", "0", events[0].String()); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.Admit(ctx, db, "a", "0", events[1].String()); !errors.Is(err, pg.ErrReuse) {
		t.Fatal(err)
	}
	locked, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer locked.Rollback()
	if _, err := locked.ExecContext(ctx, "SELECT id FROM fsm_runs WHERE id='a' FOR UPDATE"); err != nil {
		t.Fatal(err)
	}
	if r, ok, err := pg.ConsumeAny(ctx, db, step); err != nil || !ok || r.Run != "b" || r.Accepted {
		t.Fatal(r, err)
	}
	if _, ok, err := pg.ConsumeAny(ctx, db, step); !errors.Is(err, pg.ErrBusy) || ok {
		t.Fatal(ok, err)
	}
	if err := locked.Rollback(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db = open(t)
	compareSQLite(t, ctx, db, raw, events)
	if _, ok, err := pg.ConsumeAny(ctx, db, step); err != nil || ok {
		t.Fatal(ok, err)
	}
}

func compareSQLite(t *testing.T, ctx context.Context, db *sql.DB, raw []byte, events []m.Event) {
	t.Helper()
	sq, err := q.Open(filepath.Join(t.TempDir(), "connections.db"), "runs", func(_ string, b []byte) (string, error) { return string(b), nil }, q.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer sq.Close()
	if _, err := sq.DB().Exec("CREATE TABLE runs(id TEXT PRIMARY KEY); INSERT INTO runs VALUES('a')"); err != nil {
		t.Fatal(err)
	}
	for i, e := range events {
		id := fmt.Sprint(i)
		if _, err := sq.Admit(ctx, "a", id, e.String()); err != nil {
			t.Fatal(err)
		}
		ref, ok, err := sq.ConsumeNextWithDecision(ctx, "a", func(tx *sql.Tx, a q.Admission) (q.CommandDecision, error) {
			d, err := step(raw, a.Input)
			if err != nil {
				return q.CommandDecision{}, err
			}
			raw = d.Snapshot
			var effects []q.Effect
			for _, e := range d.Effects {
				effects = append(effects, q.Effect{Kind: e.Kind, Payload: e.Payload})
			}
			return q.CommandDecision{Version: a.Sequence, Accepted: d.Accepted}, sq.Enqueue(ctx, tx, "a", a.Sequence, effects)
		})
		if err != nil || !ok {
			t.Fatal(ref, err)
		}
		if i == 1 {
			rollback(t, ctx, db)
		}
		got, ok, err := pg.ConsumeAny(ctx, db, step)
		if err != nil || !ok || !got.Committed || got.Sequence != ref.Sequence || got.ID != ref.CommandID || got.Version != ref.Version || got.Accepted != (ref.Outcome == q.OutcomeAccepted) {
			t.Fatal(ref, got, err)
		}
		if i == 0 && got.Reason != "unavailable" {
			t.Fatal(got)
		}
		if again, err := pg.Admit(ctx, db, "a", id, e.String()); err != nil || got != again {
			t.Fatal(again, err)
		}
		if v, snap, err := pg.Load(ctx, db, "a"); err != nil || v != got.Version || !slices.Equal(snap, raw) {
			t.Fatal(v, string(snap), err)
		}
	}
	var want []string
	for {
		ok, err := sq.DeliverAny(ctx, func(_ context.Context, d q.Delivery[string]) error {
			want = append(want, fmt.Sprint(d.ID.Version, d.ID.Index, d.Kind, d.Data))
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
	}
	compareDelivery(t, ctx, db, want)
}

func rollback(t *testing.T, ctx context.Context, db *sql.DB) {
	t.Helper()
	broken := func(raw []byte, input string) (pg.Decision, error) {
		d, err := step(raw, input)
		d.Effects = append(d.Effects, pg.Effect{Kind: "null-payload"})
		return d, err
	}
	if _, ok, err := pg.ConsumeAny(ctx, db, broken); ok || err == nil {
		t.Fatal(ok, err)
	}
	if r, err := pg.Lookup(ctx, db, "a", "1"); err != nil || r.Committed {
		t.Fatal(r, err)
	}
	if v, _, err := pg.Load(ctx, db, "a"); err != nil || v != 1 {
		t.Fatal(v, err)
	}
	var n int
	if err := db.QueryRowContext(ctx, "SELECT count(*) FROM fsm_effects").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}

func compareDelivery(t *testing.T, ctx context.Context, db *sql.DB, want []string) {
	t.Helper()
	old, ok, err := pg.ClaimNext(ctx, db, time.Minute)
	if err != nil || !ok {
		t.Fatal(old, err)
	}
	if _, ok, err := pg.ClaimNext(ctx, db, time.Minute); err != nil || ok {
		t.Fatal(ok, err)
	}
	if _, err := db.ExecContext(ctx, "UPDATE fsm_effects SET expires=now() WHERE token>0"); err != nil {
		t.Fatal(err)
	}
	var got []string
	for {
		c, ok, err := pg.ClaimNext(ctx, db, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			break
		}
		if len(got) == 0 {
			if c.Token == old.Token || c.Version != old.Version {
				t.Fatal(c, old)
			}
			if ok, err := pg.Ack(ctx, db, old); err != nil || ok {
				t.Fatal(ok, err)
			}
		}
		got = append(got, fmt.Sprint(c.Version, c.Index, c.Kind, string(c.Payload)))
		if ok, err := pg.Ack(ctx, db, c); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
	if !slices.Equal(got, want) || len(got) != 4 {
		t.Fatal(got, want)
	}
}

func TestCompetingWorkers(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	db := open(t)
	if err := pg.Install(ctx, db); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(m.Initial())
	if err != nil {
		t.Fatal(err)
	}
	if err := pg.Create(ctx, db, "race", raw); err != nil {
		t.Fatal(err)
	}
	const n = 8
	start := make(chan struct{})
	results := make(chan error, n)
	for range n {
		go func() {
			<-start
			r, err := pg.Admit(ctx, db, "race", "once", m.EventConnect().String())
			if err == nil && (r.Sequence != 1 || r.ID != "once") {
				err = fmt.Errorf("duplicate admission: %+v", r)
			}
			results <- err
		}()
	}
	close(start)
	for range n {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pg.Admit(ctx, db, "race", "second", m.EventReady().String()); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	unlock := make(chan struct{})
	go func() {
		r, ok, err := pg.ConsumeAny(ctx, db, func(snapshot []byte, input string) (pg.Decision, error) {
			close(entered)
			select {
			case <-unlock:
				return step(snapshot, input)
			case <-ctx.Done():
				return pg.Decision{}, ctx.Err()
			}
		})
		if err == nil && (!ok || r.ID != "once" || !r.Accepted) {
			err = fmt.Errorf("unexpected first decision: %+v", r)
		}
		results <- err
	}()
	select {
	case <-entered:
	case err := <-results:
		t.Fatal("worker failed before dispatch", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	_, ok, err := pg.ConsumeAny(ctx, db, step)
	close(unlock)
	if errFirst := <-results; errFirst != nil {
		t.Fatal(errFirst)
	}
	if !errors.Is(err, pg.ErrBusy) || ok {
		t.Fatal(ok, err)
	}
	if r, ok, err := pg.ConsumeAny(ctx, db, step); err != nil || !ok || !r.Accepted || r.ID != "second" || r.Version != 2 {
		t.Fatal(r, err)
	}
	// Leave the shared test database drained regardless of test execution order.
	for range 2 {
		c, ok, err := pg.ClaimNext(ctx, db, time.Minute)
		if err != nil || !ok || c.Run != "race" {
			t.Fatal(c, ok, err)
		}
		if ok, err := pg.Ack(ctx, db, c); err != nil || !ok {
			t.Fatal(ok, err)
		}
	}
}
