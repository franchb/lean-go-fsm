package executor_test

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestCommittedMonitor(t *testing.T) {
	raw, err := os.ReadFile("declaration.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	pair, err := gotable.StartMonitorPair(doc, "active", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := pair.Commits("sub")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "monitor.db") + "?_txlock=immediate"
	db := setupReceipts(t, path)
	q := m.CommandRequest{Workflow: "sub", Operation: "bulk", Event: m.EventBulk()}
	first, err := reconcile(t, db, q, true, (*sql.Tx).Rollback)
	if err != nil {
		t.Fatal(err)
	}
	if err = first.Receipt.ReportCommit(m.RolledBack, stream); err != nil {
		t.Fatal(err)
	}
	if err = first.Receipt.ReportCommit(m.Indeterminate, stream); !errors.Is(err, m.ErrUnresolved) || pair.Position() != 0 {
		t.Fatal(pair.Position(), err)
	}
	committed, err := reconcile(t, db, q, true, (*sql.Tx).Commit)
	if err != nil {
		t.Fatal(err)
	}
	r := *committed.Receipt
	bad := r
	bad.Revision++
	if err = bad.ReportCommit(m.Committed, stream); !errors.Is(err, gotable.ErrRevisionGap) {
		t.Fatal(err)
	}
	for _, change := range []func(*m.CommandReceipt){
		func(r *m.CommandReceipt) { r.Workflow = "other" },
		func(r *m.CommandReceipt) { r.Before = r.State },
		func(r *m.CommandReceipt) { r.Result = "different" },
		func(r *m.CommandReceipt) { r.Actions = r.Actions[:1] },
	} {
		invalid := r
		change(&invalid)
		if err = invalid.ReportCommit(m.Committed, stream); !errors.Is(err, gotable.ErrDiverged) || pair.Position() != 0 {
			t.Fatal(invalid, pair.Position(), err)
		}
	}
	if err = r.ReportCommit(m.Committed, stream); err != nil {
		t.Fatal(err)
	}
	c := command{db: db, id: q.Operation, failAt: 1, attempts: [][]fsmtest.ExecutionStep{nil}}
	if _, err = committed.Plan.DeliverNext(t.Context(), func(m.DeliveryKey) m.ExternalHandlers { return &c }); !errors.Is(err, errInjected) {
		t.Fatal(err)
	}
	saved, err := pair.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db = openStore(t, path)
	resumed, err := gotable.RestoreMonitorPair(doc, saved, 1)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := resumed.Commits("sub")
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reconcile(t, db, q, true, (*sql.Tx).Commit)
	if err != nil || replay.Plan != nil {
		t.Fatal(replay, err)
	}
	if err = replay.Receipt.ReportCommit(m.Committed, restarted); err != nil {
		t.Fatal(err)
	}
	want, err := gotable.StartMonitorPair(doc, "active", nil)
	if err != nil {
		t.Fatal(err)
	}
	obs := gotable.Observation{Handled: true, Event: "bulk", State: "cancelling", Actions: []string{"suspendAccess", "removeShares", "removeShares", "recordCancellation", "notifyProvider", "notifyOwner"}}
	if err = want.Observe(obs); err != nil {
		t.Fatal(err)
	}
	if resumed.Position() != 1 || !reflect.DeepEqual(want.Memory(), resumed.Memory()) || !resumed.Memory().Flags[0] || resumed.Status()[0].Pending {
		t.Fatal(resumed.Memory())
	}
}
