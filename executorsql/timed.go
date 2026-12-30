package executorsql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/franchb/lean-go-fsm/gotable"
	"github.com/franchb/lean-go-fsm/internal/gofactory"
)

// ErrTimedChart indicates a mismatch between the command, clock checkpoint,
// generated decision and timed workflow declaration.
var ErrTimedChart = errors.New("executorsql: expected matching timed chart and decision")

// TimedStore binds executor workflows to one immutable chart document. It
// may be shared between workers. All ticks must use the same persistent clock.
type TimedStore struct {
	store              *Store
	doc, model, module string
	events, timeouts   map[string]string
	external           map[string]bool
}

// Timed accepts the same Table.Write document used to generate the executor.
// Its exact bytes identify the model across restarts.
func (s *Store) Timed(doc string) (*TimedStore, error) {
	table, err := gotable.Read(strings.NewReader(doc))
	if err != nil {
		return nil, err
	}
	if table.Hierarchy == nil || len(table.Hierarchy.Timers) == 0 || table.Executor == nil {
		return nil, ErrTimedChart
	}
	t := &TimedStore{store: s, doc: doc, model: fmt.Sprintf("%x", sha256.Sum256([]byte(doc))),
		module: table.Module(), events: map[string]string{}, timeouts: map[string]string{}, external: map[string]bool{}}
	for _, e := range table.Events {
		t.events[t.module+".Event."+gofactory.Constructor(e)] = e
	}
	for _, d := range table.Hierarchy.Timers {
		t.timeouts[t.module+".Event."+gofactory.Constructor(d.Timeout)] = d.Timeout
	}
	for _, p := range table.Executor.Phases {
		t.external[p.Action] = p.Phase == gotable.AfterCommit
	}
	return t, nil
}

func (t *TimedStore) stateName(label string) string {
	return t.module + ".State." + gofactory.Constructor(label)
}

func (t *TimedStore) actions(labels []string) (all, post []string) {
	for _, label := range labels {
		name := t.module + ".Action." + gofactory.Constructor(label)
		all = append(all, name)
		if t.external[label] {
			post = append(post, name)
		}
	}
	return all, post
}

// CreateOrRestore commits the initial clocks and StageStart output together.
// A restore validates the saved clocks without rearming any deadline.
func (t *TimedStore) CreateOrRestore(ctx context.Context, w string, now uint64, stage func(*sql.Tx) (Startup, error)) (Instance, error) {
	if stage == nil {
		return Instance{}, errors.New("executorsql: missing timed startup callback")
	}
	return t.store.createOrRestore(ctx, w, func(tx *sql.Tx) (Startup, error) {
		chart, actions, err := gotable.StartTimedChart(t.doc, w, now)
		if err != nil {
			return Startup{}, err
		}
		start, err := stage(tx)
		if err != nil {
			return Startup{}, err
		}
		_, post := t.actions(actions)
		if start.State != t.stateName(chart.State()) || !slices.Equal(start.Plan.Actions, post) {
			return Startup{}, ErrTimedChart
		}
		return start, t.save(ctx, tx, w, 0, chart)
	}, func(tx *sql.Tx, found Instance) error {
		_, err := t.restore(ctx, tx, w, found.State, found.Revision)
		return err
	})
}

// Execute accepts ordinary qualified events. Reserved timeout events and
// operation IDs must go through Deliver. A disabled input runs no handlers.
func (t *TimedStore) Execute(ctx context.Context, q Request, now uint64, stage Stage) (Result, error) {
	label, ok := t.events[q.Event]
	if !ok || t.timeouts[q.Event] != "" || strings.HasPrefix(q.Operation, timeoutPrefix) {
		return Result{}, ErrTimedChart
	}
	return t.command(ctx, q, stage, func(chart *gotable.TimedChart) (timedDecision, error) {
		return chart.Dispatch(label, now)
	})
}

// Deliver authorizes the activation and commits its timeout decision under
// the same lock as ordinary events. Stage with d.Operation(), d.Event and
// the same input bytes. Early or retired tokens produce no receipt or work.
// A duplicate of a committed callback returns the original receipt as replay.
func (t *TimedStore) Deliver(ctx context.Context, d Timeout, now uint64, input []byte, stage Stage) (Result, error) {
	label, ok := t.timeouts[d.Event]
	if !ok {
		return Result{}, ErrTimedChart
	}
	q := Request{Workflow: d.Workflow, Operation: d.Operation(), Event: d.Event, Input: input}
	return t.command(ctx, q, stage, func(chart *gotable.TimedChart) (timedDecision, error) {
		token, due, live := chart.Pending(label)
		if !live || token != d.Token || due != d.Due {
			return timedDecision{}, nil
		}
		return chart.Deliver(d.Token, now)
	})
}

type timedDecision = gotable.Decision[string, string]

func (t *TimedStore) command(ctx context.Context, q Request, stage Stage,
	decide func(*gotable.TimedChart) (timedDecision, error)) (Result, error) {
	if stage == nil {
		return Result{}, errors.New("executorsql: missing timed stage callback")
	}
	return t.store.execute(ctx, q, func(tx *sql.Tx, state string, next uint64) (Proposal, error) {
		chart, err := t.restore(ctx, tx, q.Workflow, state, next-1)
		if err != nil {
			return Proposal{}, err
		}
		d, err := decide(chart)
		if err != nil || !d.Handled {
			return Proposal{}, err
		}
		p, err := stage(tx, state, next)
		if err != nil {
			return Proposal{}, err
		}
		actions, post := t.actions(d.Actions)
		if p.Receipt == nil || p.Receipt.State != t.stateName(d.State) ||
			!slices.Equal(p.Receipt.Actions, actions) || p.Receipt.ExternalCount != len(post) {
			return Proposal{}, ErrTimedChart
		}
		return p, t.save(ctx, tx, q.Workflow, next, chart)
	}, nil, t.model)
}
