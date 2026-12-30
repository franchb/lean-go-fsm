package timers_test

import (
	"bytes"
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	m "example.org/sql-timers/machine"
	"example.org/sql-timers/upload"
	sqlfsm "github.com/franchb/lean-go-fsm/executorsql"
)

func TestTimedExecutor(t *testing.T) {
	run := func(t *testing.T, db database) {
		t.Run("restart", func(t *testing.T) { restart(t, db) })
		t.Run("cancel", func(t *testing.T) { race(t, db, "cancel", upload.Cancel{Attempt: 1}) })
		t.Run("reentry", func(t *testing.T) { race(t, db, "reentry", upload.Retry{Attempt: 1}) })
	}
	t.Run("SQLite", func(t *testing.T) {
		run(t, database{"sqlite3", filepath.Join(t.TempDir(), "timers.db") + "?_busy_timeout=10000"})
	})
	if dsn := os.Getenv("FSM_POSTGRES_DSN"); dsn != "" {
		if !strings.HasPrefix(dsn, "host=/tmp/lean-go-fsm-pg.") {
			t.Fatal("use a private test cluster")
		}
		t.Run("PostgreSQL", func(t *testing.T) { run(t, database{"postgres", dsn}) })
	}
}

func (c client) due(t *testing.T, now uint64, n int) sqlfsm.Timeout {
	t.Helper()
	rows, err := c.timed.Due(t.Context(), now, 10)
	if err != nil || len(rows) != n {
		t.Fatal(now, rows, err)
	}
	if n == 0 {
		return sqlfsm.Timeout{}
	}
	return rows[0]
}

func rejectUnauthorized(t *testing.T, c client, d sqlfsm.Timeout, q command) {
	t.Helper()
	ctx := t.Context()
	for _, mutate := range []func(*sqlfsm.Timeout){
		func(d *sqlfsm.Timeout) { d.Token.Activation++ },
		func(d *sqlfsm.Timeout) { d.Token.Owner += "other" },
		func(d *sqlfsm.Timeout) { d.Due-- },
	} {
		bad := d
		mutate(&bad)
		if r, err := c.timed.Deliver(ctx, bad, 105, q.Input, q.stage); err != nil || r.Receipt != nil {
			t.Fatal(r, err)
		}
	}
	if out, err := c.timed.Deliver(ctx, d, 104, q.Input, q.stage); err != nil || out.Receipt != nil {
		t.Fatal(out, err)
	}
	if _, err := c.store.Execute(ctx, q.Request, q.stage); !errors.Is(err, sqlfsm.ErrTimedChart) {
		t.Fatal("plain executor bypass", err)
	}
	miss := bind(t, d.Workflow, "miss", upload.Retry{Attempt: 2})
	if r, err := c.timed.Execute(ctx, miss.Request, 104, miss.stage); err != nil || r.Receipt != nil {
		t.Fatal("miss changed the chart", r, err)
	}
	miss.Operation = d.Operation()
	if _, err := c.timed.Execute(ctx, miss.Request, 104, miss.stage); !errors.Is(err, sqlfsm.ErrTimedChart) {
		t.Fatal("borrowed timeout operation", err)
	}
	ordinary := q.Request
	ordinary.Operation = "forged"
	if _, err := c.timed.Execute(ctx, ordinary, 105, q.stage); !errors.Is(err, sqlfsm.ErrTimedChart) {
		t.Fatal("ordinary timeout", err)
	}
}

func restart(t *testing.T, db database) {
	const w = "overdue"
	ctx := t.Context()
	c := db.open(t)
	c.start(t, w, 100, true, 0)
	c.due(t, 104, 0)
	d := c.due(t, 105, 1)
	if d.Workflow != w || d.Due != 105 || d.Event != m.EventExpireV0().String() {
		t.Fatal(d)
	}
	q := bind(t, w, d.Operation(), upload.Expire{})
	rejectUnauthorized(t, c, d, q)
	if err := c.db.Close(); err != nil {
		t.Fatal(err)
	}
	c = db.open(t)
	c.start(t, w, 120, false, 0)
	if got := c.due(t, 120, 1); got != d {
		t.Fatal("restart rearmed the clock", got, d)
	}
	// Receipt validation runs after the local write, checkpoint and deadline changes.
	_, err := c.timed.Deliver(ctx, d, 120, q.Input, func(tx *sql.Tx, s string, rev uint64) (sqlfsm.Proposal, error) {
		p, err := q.stage(tx, s, rev)
		if err == nil && p.Receipt != nil {
			p.Receipt.Revision++
		}
		return p, err
	})
	if !errors.Is(err, sqlfsm.ErrConflict) {
		t.Fatal(err)
	}
	c.writes(t, w, "disarm", 0, 0)
	if got := c.due(t, 120, 1); got != d {
		t.Fatal("rollback lost activation", got)
	}
	if _, err := c.store.Revision(ctx, w, 1); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	// Lose a successful commit reply, restart, then retry the same activation.
	if _, err := c.timed.Deliver(ctx, d, 121, q.Input, q.stage); err != nil {
		t.Fatal(err)
	}
	if err := c.db.Close(); err != nil {
		t.Fatal(err)
	}
	c = db.open(t)
	c.start(t, w, 130, false, 1)
	c.due(t, math.MaxUint64, 0)
	out, err := c.timed.Deliver(ctx, d, 130, q.Input, q.stage)
	if err != nil || !out.Replay || out.Receipt == nil || out.Receipt.Revision != 1 ||
		out.Receipt.State != m.StateExpiredV1().String() || !bytes.Equal(out.Receipt.Input, q.Input) {
		t.Fatal(out, err)
	}
	if _, err := c.timed.Deliver(ctx, d, 130, []byte("changed"), q.stage); !errors.Is(err, sqlfsm.ErrConflict) {
		t.Fatal(err)
	}
	c.writes(t, w, "disarm", 1, 0)
	c.drain(t, w, d.Operation(), 1, 2, 0)
}

func race(t *testing.T, db database, w string, ordinary upload.Input) {
	ctx := t.Context()
	a, b := db.open(t), db.open(t)
	a.start(t, w, 10, true, 0)
	d := b.due(t, 15, 1)
	q := bind(t, w, "change", ordinary)
	fired := bind(t, w, d.Operation(), upload.Expire{})
	ready := make(chan struct{})
	type response struct {
		out sqlfsm.Result
		err error
	}
	results := make(chan response, 2)
	go func() {
		<-ready
		r, err := a.timed.Execute(ctx, q.Request, 15, q.stage)
		results <- response{r, err}
	}()
	go func() {
		<-ready
		r, err := b.timed.Deliver(ctx, d, 15, fired.Input, fired.stage)
		results <- response{r, err}
	}()
	close(ready)
	var winner *sqlfsm.Receipt
	for range 2 {
		r := <-results
		if r.err != nil || r.out.Replay {
			t.Fatal(r)
		}
		if r.out.Receipt != nil {
			if winner != nil {
				t.Fatal("both committed", winner, r.out.Receipt)
			}
			winner = r.out.Receipt
		}
	}
	if winner == nil || winner.Revision != 1 {
		t.Fatal(winner)
	}
	if winner.Operation == d.Operation() {
		a.writes(t, w, "disarm", 1, 0)
		a.due(t, math.MaxUint64, 0)
		a.drain(t, w, d.Operation(), 1, 2, 0)
		return
	}
	a.writes(t, w, "disarm", 1, 1)
	if winner.Operation != "change" {
		t.Fatal(winner)
	}
	if out, err := a.timed.Deliver(ctx, d, 20, fired.Input, fired.stage); err != nil || out.Receipt != nil {
		t.Fatal("stale activation", out, err)
	}
	if w == "cancel" {
		a.due(t, math.MaxUint64, 0)
		a.drain(t, w, "change", 1, 1, 1)
		return
	}
	a.writes(t, w, "arm", 1, 1)
	next := a.due(t, 20, 1)
	if next.Operation() == d.Operation() || next.Due != 20 || next.Token.Activation != d.Token.Activation+1 ||
		winner.Before != winner.State {
		t.Fatal(winner, d, next)
	}
	retry := bind(t, w, next.Operation(), upload.Expire{})
	out, err := a.timed.Deliver(ctx, next, 20, retry.Input, retry.stage)
	if err != nil || out.Receipt == nil || out.Receipt.Revision != 2 {
		t.Fatal(out, err)
	}
	a.writes(t, w, "disarm", 2, 1)
	a.drain(t, w, next.Operation(), 2, 2, 0)
}
