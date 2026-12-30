package timers_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"

	m "example.org/sql-timers/machine"
	"example.org/sql-timers/upload"
	sqlfsm "github.com/franchb/lean-go-fsm/executorsql"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
)

type database struct{ driver, dsn string }
type client struct {
	db    *sql.DB
	store *sqlfsm.Store
	timed *sqlfsm.TimedStore
}

func (d database) open(t *testing.T) client {
	t.Helper()
	db, err := sql.Open(d.driver, d.dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	store, err := sqlfsm.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	doc, err := os.ReadFile("chart.json")
	if err != nil {
		t.Fatal(err)
	}
	timed, err := store.Timed(string(doc))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(t.Context(), `CREATE TABLE IF NOT EXISTS upload_writes (
		workflow TEXT NOT NULL, action TEXT NOT NULL, requested INTEGER NOT NULL, active INTEGER NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	return client{db, store, timed}
}

type local struct {
	tx       *sql.Tx
	workflow string
}

func (l local) write(ctx context.Context, action string, a upload.Arguments) error {
	if action != "open" && a.Active != 1 {
		return fmt.Errorf("wrong active attempt for %s: %+v", action, a)
	}
	_, err := l.tx.ExecContext(ctx, "INSERT INTO upload_writes VALUES($1,$2,$3,$4)", l.workflow, action, a.Requested, a.Active)
	return err
}
func (l local) Arm(ctx context.Context, a upload.Arguments) error { return l.write(ctx, "arm", a) }
func (l local) Disarm(ctx context.Context, a upload.Arguments) error {
	return l.write(ctx, "disarm", a)
}

// Startup has no command payload.
type startup struct{ local }

func (s startup) Arm(ctx context.Context) error { return s.write(ctx, "open", upload.Arguments{}) }
func (s startup) Disarm(context.Context) error  { return errors.New("unexpected startup disarm") }

func (c client) start(t *testing.T, w string, now uint64, created bool, rev uint64) {
	t.Helper()
	ctx := t.Context()
	instance, err := c.timed.CreateOrRestore(ctx, w, now, func(tx *sql.Tx) (sqlfsm.Startup, error) {
		d, p, err := m.StageStart(ctx, w, sqlfsm.StartupOperation, nil, startup{local{tx, w}})
		return sqlfsm.Startup{State: d.State.String(), Plan: sqlfsm.Plan(p)}, err
	})
	if err != nil || instance.Created != created || instance.Revision != rev {
		t.Fatal(instance, err)
	}
	c.writes(t, w, "open", 1, 0)
}

func (c client) writes(t *testing.T, w, name string, want, requested int) {
	t.Helper()
	var count, sum int
	err := c.db.QueryRowContext(t.Context(), `SELECT count(*),COALESCE(sum(requested),0)
        FROM upload_writes WHERE workflow=$1 AND action=$2`, w, name).Scan(&count, &sum)
	if err != nil || count != want || sum != requested {
		t.Fatalf("%s %s: %d writes, requested=%d, want %d/%d: %v", w, name, count, sum, want, requested, err)
	}
}

type command struct {
	sqlfsm.Request
	stage sqlfsm.Stage
}

func bind(t *testing.T, w, op string, input upload.Input) command {
	t.Helper()
	ctx := t.Context()
	req := upload.CommandRequest{Workflow: w, Operation: op, Input: input}
	raw, err := req.MachineRequest()
	if err != nil {
		t.Fatal(err)
	}
	q := sqlfsm.Request{Workflow: w, Operation: op, Event: raw.Event.String(), Input: raw.Input}
	return command{q, func(tx *sql.Tx, name string, revision uint64) (sqlfsm.Proposal, error) {
		state, err := m.StateByName(name)
		if err != nil {
			return sqlfsm.Proposal{}, err
		}
		p, err := upload.StageCommand(ctx, req, m.CommandEvidence{CanStage: true}, state, revision, local{tx, w})
		if err != nil || p.Receipt == nil {
			return sqlfsm.Proposal{}, err
		}
		payload, err := json.Marshal(p.Plan)
		return sqlfsm.Proposal{Receipt: (*sqlfsm.Receipt)(p.Receipt), Payload: payload}, err
	}}
}

type call struct {
	key  sqlfsm.Key
	args upload.Arguments
}

type provider struct {
	key       sqlfsm.Key
	delivered *[]call
}

func (p provider) Notify(_ context.Context, a upload.Arguments) error {
	*p.delivered = append(*p.delivered, call{p.key, a})
	return nil
}

func (c client) drain(t *testing.T, w, op string, rev uint64, count int, requested uint8) {
	t.Helper()
	ctx := t.Context()
	var sent, expected []call
	for i := range count {
		want := sqlfsm.Key{Workflow: w, Operation: op, Ordinal: i}
		expected = append(expected, call{want, upload.Arguments{Active: 1, Requested: requested}})
		err := c.store.DeliverNext(ctx, w, func(p sqlfsm.Pending) error {
			if p.Revision != rev || p.Key() != want {
				return fmt.Errorf("got revision %d key %+v, want %d %+v", p.Revision, p.Key(), rev, want)
			}
			var plan upload.EffectPlan
			if err := json.Unmarshal(p.Payload, &plan); err != nil {
				return err
			}
			if plan.Plan.Workflow != w || plan.Plan.Operation != op || !slices.Equal(plan.Plan.Actions, p.Plan.Actions) {
				return fmt.Errorf("plan mismatch at key %+v", want)
			}
			plan.Plan.Next = p.Plan.Next
			_, err := plan.DeliverNext(ctx, func(key m.DeliveryKey) upload.ExternalHandlers {
				return provider{sqlfsm.Key(key), &sent}
			})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(sent, expected) {
		t.Fatalf("provider got %+v, want %+v", sent, expected)
	}
	if _, err := c.store.Head(ctx, w); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unexpected pending work", err)
	}
}
