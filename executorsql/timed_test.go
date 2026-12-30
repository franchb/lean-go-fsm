package executorsql_test

import (
	"database/sql"
	"errors"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/franchb/lean-go-fsm/deadline"
	sqlfsm "github.com/franchb/lean-go-fsm/executorsql"
	"github.com/franchb/lean-go-fsm/gotable"
	_ "github.com/lib/pq"
)

func timedDocument(t *testing.T) string {
	t.Helper()
	chart := gotable.GuardedChart[string, string, string, uint8]{
		Name: "Clock", Initial: "parent",
		Nodes:  []gotable.Node[string, string]{{ID: "parent", Initial: "active"}, {ID: "active", Parent: "parent"}, {ID: "done", Entry: []string{"notify"}}},
		Fields: []string{"attempt"}, InitialData: []uint8{1}, Domain: [][]uint8{{1}},
		Inputs:  []gotable.Tuple[string, uint8]{{Kind: "retry", Values: []uint8{1}}, {Kind: "long", Values: []uint8{0}}, {Kind: "short", Values: []uint8{0}}},
		Actions: []string{"arm", "cancel", "open", "close", "notify"},
		Handlers: []gotable.GuardedHandler[string, string, string, uint8]{
			{TupleRule: gotable.TupleRule[string, string, string, uint8]{Source: "active", Event: "retry", Target: "active", When: []gotable.Compare{gotable.Equal}}},
		},
		Timers: []gotable.TimerSpec{
			{Owner: "parent", Target: "done", Timeout: "long", Arm: "open", Cancel: "close", Delay: math.MaxUint64 - 1},
			{Owner: "active", Target: "done", Timeout: "short", Arm: "arm", Cancel: "cancel", Delay: 3},
		},
		Executor: &gotable.Executor[string]{Phases: []gotable.ActionPhase[string]{
			{Action: "arm", Phase: gotable.Transactional}, {Action: "cancel", Phase: gotable.Transactional},
			{Action: "open", Phase: gotable.Transactional}, {Action: "close", Phase: gotable.Transactional},
			{Action: "notify", Phase: gotable.AfterCommit},
		}},
	}
	table, err := chart.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := table.Write(&b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestTimedStore(t *testing.T) {
	databases := map[string]string{
		"sqlite3": filepath.Join(t.TempDir(), "clocks.db") + "?_busy_timeout=10000",
	}
	if dsn := os.Getenv("FSM_POSTGRES_DSN"); dsn != "" {
		if !strings.HasPrefix(dsn, "host=/tmp/lean-go-fsm-pg.") {
			t.Fatal("use a private test cluster")
		}
		databases["postgres"] = dsn
	}
	for driver, dsn := range databases {
		t.Run(driver, func(t *testing.T) {
			db, err := sql.Open(driver, dsn)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			store, err := sqlfsm.Open(t.Context(), db)
			if err != nil {
				t.Fatal(err)
			}
			testTimedStore(t, store)
		})
	}
}

func testTimedStore(t *testing.T, store *sqlfsm.Store) {
	const w = "nested-clocks"
	ctx := t.Context()
	timed, other := openTimedModel(t, store, w)
	due := func(now uint64, limit int) []sqlfsm.Timeout {
		t.Helper()
		rows, err := timed.Due(ctx, now, limit)
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	first := due(math.MaxUint64, 2)
	if len(first) != 2 || first[0].Due != 4 || first[1].Due != math.MaxUint64 ||
		!slices.Equal(due(math.MaxUint64, 1), first[:1]) || !slices.Equal(due(math.MaxUint64-1, 2), first[:1]) {
		t.Fatal(first)
	}
	if _, err := timed.Due(ctx, 0, 0); err == nil {
		t.Fatal("accepted zero deadline limit")
	}
	change := sqlfsm.Request{Workflow: w, Operation: "change", Event: "GoClock.Event.RetryV1"}
	reenter := func(_ *sql.Tx, before string, rev uint64) (sqlfsm.Proposal, error) {
		return sqlfsm.Proposal{Receipt: &sqlfsm.Receipt{Workflow: w, Operation: change.Operation, Before: before, State: before,
			Event: change.Event, Revision: rev, Actions: []string{"GoClock.Action.Cancel", "GoClock.Action.Arm"}}}, nil
	}
	if _, err := store.ExecuteWithPolicy(ctx, change, reenter, nil); !errors.Is(err, sqlfsm.ErrTimedChart) {
		t.Fatal(err)
	}
	if _, err := other.Execute(ctx, change, 4, reenter); !errors.Is(err, sqlfsm.ErrTimedChart) {
		t.Fatal(err)
	}
	rejectBadStages(t, timed, change, reenter)
	if got := due(math.MaxUint64, 2); !slices.Equal(got, first) {
		t.Fatal("failed stage changed clocks", got)
	}
	if _, err := timed.Execute(ctx, change, math.MaxUint64, reenter); !errors.Is(err, deadline.ErrExhausted) {
		t.Fatal(err)
	}
	if out, err := timed.Execute(ctx, change, 4, reenter); err != nil || out.Receipt == nil || out.Receipt.Revision != 1 {
		t.Fatal(out, err)
	}
	if out, err := timed.Execute(ctx, change, 5, reenter); err != nil || !out.Replay {
		t.Fatal(out, err)
	}
	next := due(math.MaxUint64, 2)
	if len(next) != 2 || next[0].Due != 7 || next[0].Operation() == first[0].Operation() || next[1] != first[1] {
		t.Fatal(first, next)
	}
	if out, err := timed.Deliver(ctx, first[0], 7, nil, reenter); err != nil || out.Receipt != nil {
		t.Fatal(out, err)
	}
	raceTimeout(t, timed, next[0])
	if rows := due(math.MaxUint64, 2); len(rows) != 0 {
		t.Fatal(rows)
	}
	p, err := store.Head(ctx, w)
	if err != nil || p.Revision != 2 || p.Key() != (sqlfsm.Key{Workflow: w, Operation: next[0].Operation()}) || string(p.Payload) != "saved" {
		t.Fatal(p, err)
	}
}

func rejectBadStages(t *testing.T, timed *sqlfsm.TimedStore, change sqlfsm.Request, reenter sqlfsm.Stage) {
	t.Helper()
	ctx := t.Context()
	for _, mutate := range []func(*sqlfsm.Receipt){
		func(r *sqlfsm.Receipt) { r.State = "wrong" },
		func(r *sqlfsm.Receipt) { r.Actions = nil },
		func(r *sqlfsm.Receipt) { r.ExternalCount = 1 },
	} {
		_, err := timed.Execute(ctx, change, 4, func(tx *sql.Tx, s string, n uint64) (sqlfsm.Proposal, error) {
			p, err := reenter(tx, s, n)
			mutate(p.Receipt)
			return p, err
		})
		if !errors.Is(err, sqlfsm.ErrTimedChart) {
			t.Fatal("accepted inconsistent stage", err)
		}
	}
}

func openTimedModel(t *testing.T, store *sqlfsm.Store, w string) (*sqlfsm.TimedStore, *sqlfsm.TimedStore) {
	t.Helper()
	ctx := t.Context()
	doc := timedDocument(t)
	timed, err := store.Timed(doc)
	if err != nil {
		t.Fatal(err)
	}
	start := func(*sql.Tx) (sqlfsm.Startup, error) {
		return sqlfsm.Startup{State: "GoClock.State.ActiveV1", Plan: sqlfsm.Plan{Workflow: w, Operation: sqlfsm.StartupOperation}}, nil
	}
	if _, err := timed.CreateOrRestore(ctx, w, 2, start); !errors.Is(err, deadline.ErrExhausted) {
		t.Fatal(err)
	}
	if i, err := timed.CreateOrRestore(ctx, w, 1, start); err != nil || !i.Created {
		t.Fatal(i, err)
	}
	other, err := store.Timed(doc + " ")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.CreateOrRestore(ctx, w, 1, start); !errors.Is(err, sqlfsm.ErrTimedChart) {
		t.Fatal(err)
	}
	if rows, err := other.Due(ctx, math.MaxUint64, 10); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
	return timed, other
}

func raceTimeout(t *testing.T, timed *sqlfsm.TimedStore, d sqlfsm.Timeout) {
	t.Helper()
	var calls atomic.Int32
	stage := func(_ *sql.Tx, before string, rev uint64) (sqlfsm.Proposal, error) {
		calls.Add(1)
		return sqlfsm.Proposal{Receipt: &sqlfsm.Receipt{Workflow: d.Workflow, Operation: d.Operation(), Event: d.Event, Before: before,
			State: "GoClock.State.DoneV1", Revision: rev, Actions: []string{"GoClock.Action.Cancel", "GoClock.Action.Close", "GoClock.Action.Notify"}, ExternalCount: 1},
			Payload: []byte("saved")}, nil
	}
	type answer struct {
		out sqlfsm.Result
		err error
	}
	results := make(chan answer, 2)
	ctx := t.Context()
	for range 2 {
		go func() {
			out, err := timed.Deliver(ctx, d, d.Due, nil, stage)
			results <- answer{out, err}
		}()
	}
	a, b := <-results, <-results
	for _, r := range []answer{a, b} {
		if r.err != nil || r.out.Receipt == nil || r.out.Receipt.Revision != 2 {
			t.Fatal(r)
		}
	}
	if a.out.Replay == b.out.Replay || calls.Load() != 1 {
		t.Fatal(a, b, calls.Load())
	}
}
