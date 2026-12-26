package executor_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

var afterAck = fsmtest.NamedPoint("provider-ack")
var afterFailure = fsmtest.NamedPoint("provider-failure")

func planBytes(t *testing.T, p *m.EffectPlan) []byte {
	t.Helper()
	if p == nil {
		return nil
	}
	if err := p.Validate(); err != nil {
		t.Fatalf("refusing to persist invalid plan: %v", err)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatalf("marshal plan %v: %v", p, err)
	}
	return raw
}

// Match the whole previous plan so a stale worker cannot overwrite progress.
func savePlan(t *testing.T, db interface {
	Exec(string, ...any) (sql.Result, error)
}, old *m.EffectPlan, next m.EffectPlan) {
	t.Helper()
	r, err := db.Exec("UPDATE subscription SET plan=? WHERE plan IS ?", planBytes(t, &next), planBytes(t, old))
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("save plan updated %d rows: %v", n, err)
	}
}

func stageBulk(t *testing.T, db *sql.DB, stop fsmtest.RecoveryPoint) {
	ctx := t.Context()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	c := command{db: db, id: "bulk", stop: stop, attempts: [][]fsmtest.ExecutionStep{nil}}
	handled, err := c.stage(ctx, tx, func(s m.State, h m.LocalHandlers) (m.Decision, error) {
		d, p, err := m.Stage(ctx, "sub", c.id, s, m.EventBulk(), h)
		if err == nil && d.Handled {
			savePlan(t, tx, nil, p)
		}
		return d, err
	})
	if err != nil || !handled {
		t.Fatalf("stage bulk: handled=%v, err=%v", handled, err)
	}
	if _, err := c.commit(tx); err != nil {
		t.Fatal(err)
	}
}

func loadPlan(t *testing.T, db *sql.DB) m.EffectPlan {
	t.Helper()
	var raw []byte
	if err := db.QueryRow("SELECT plan FROM subscription").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var p m.EffectPlan
	if raw == nil {
		return p
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	return p
}

func deliverBulk(t *testing.T, db *sql.DB, stop fsmtest.RecoveryPoint) {
	p := loadPlan(t, db)
	for p.Next < len(p.Actions) {
		c := command{db: db, stop: stop, attempts: [][]fsmtest.ExecutionStep{nil}}
		if stop == afterFailure {
			c.failAt = 1
		}
		next, err := p.DeliverNext(t.Context(), func(key m.DeliveryKey) m.ExternalHandlers {
			c.id = fmt.Sprintf("%s/%s/%d", key.Workflow, key.Operation, key.Ordinal)
			return &c
		})
		if stop == afterFailure {
			if !errors.Is(err, errInjected) || !reflect.DeepEqual(next, p) {
				t.Fatalf("failed delivery returned %+v, %v, want unchanged %+v", next, err, p)
			}
			want := []fsmtest.ExecutionStep{bind("sub/bulk/0", "", "NotifyProvider")}
			if !reflect.DeepEqual(c.attempts[0], want) {
				t.Fatalf("failed call %v, want %v", c.attempts[0], want)
			}
			c.checkpoint(afterFailure)
		}
		if err != nil || next.Next != p.Next+1 {
			t.Fatalf("deliver occurrence %d: %+v, %v", p.Next, next, err)
		}
		savePlan(t, db, &p, next)
		c.checkpoint(afterAck)
		p = next
	}
}

func TestDurableWorker(t *testing.T) {
	path := os.Getenv("EXECUTOR_CRASH_DB")
	if path == "" {
		return
	}
	db := openStore(t, path)
	stop := fsmtest.RecoveryPoint(os.Getenv("EXECUTOR_CRASH_POINT"))
	stageBulk(t, db, stop)
	deliverBulk(t, db, stop)
	t.Fatalf("worker missed %s", stop)
}

func checkBulk(t *testing.T, db *sql.DB, next, delivered int, attempts ...string) {
	t.Helper()
	got, err := durable(db)
	if err != nil {
		t.Fatal(err)
	}
	want := m.EffectPlan{Workflow: "sub", Operation: "bulk", Next: next,
		Actions: []string{"GoCancellation.Action.NotifyProvider", "GoCancellation.Action.NotifyOwner"}}
	local := []string{"SuspendAccess", "RemoveShares", "RemoveShares", "RecordCancellation"}
	if next < 0 {
		checkSnapshot(t, db, active)
		want = m.EffectPlan{}
		local = nil
	} else {
		checkSnapshot(t, db, cancelling(delivered))
	}
	if p := loadPlan(t, db); !reflect.DeepEqual(p, want) {
		t.Fatalf("plan %+v, want %+v", p, want)
	}
	if !slices.Equal(got.Actions, local) || !slices.Equal(got.Attempts, attempts) {
		t.Fatalf("local %q, attempts %q, want %q and %q", got.Actions, got.Attempts, local, attempts)
	}
}

func TestDurableBulk(t *testing.T) {
	const provider = "sub/bulk/0/NotifyProvider"
	const owner = "sub/bulk/1/NotifyOwner"
	for _, tc := range []struct {
		point         fsmtest.RecoveryPoint
		next          int
		before, final []string
	}{
		{fsmtest.BeforeCommit, -1, nil, []string{provider, owner}},
		{fsmtest.AfterCommit, 0, nil, []string{provider, owner}},
		{afterFailure, 0, nil, []string{provider, owner}},
		{fsmtest.AfterDelivery, 0, []string{provider}, []string{provider, provider, owner}},
		{afterAck, 1, []string{provider}, []string{provider, owner}},
	} {
		t.Run(string(tc.point), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bulk.db")
			db := setup(t, path)
			// Deduplicate by occurrence key alone, independent of handler name.
			if _, err := db.Exec(`ALTER TABLE subscription ADD COLUMN plan BLOB;
				CREATE UNIQUE INDEX occurrence ON delivered(id)`); err != nil {
				t.Fatal(err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			if stop, err := crashWorker(t.Context(), path, "bulk", tc.point, "TestDurableWorker"); err != nil || stop.Point != tc.point {
				t.Fatal(stop, err)
			}
			db = openStore(t, path)
			checkBulk(t, db, tc.next, len(tc.before), tc.before...)
			if tc.point == fsmtest.BeforeCommit {
				stageBulk(t, db, "")
			}
			deliverBulk(t, db, "")
			checkBulk(t, db, 2, 2, tc.final...)
		})
	}
}
