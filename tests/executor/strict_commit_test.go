package executor_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/gotable"
)

func TestStrictRedeliveryAfterRestart(t *testing.T) {
	raw, err := os.ReadFile("declaration.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(raw)
	pair, err := gotable.StartMonitorPair(doc, "active", nil)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "strict.db") + "?_txlock=immediate"
	db := setupReceipts(t, path)
	// Expiring monitor evidence must leave the original command ID reserved.
	_, err = db.Exec(`
		CREATE TABLE evidence(workflow TEXT, revision INTEGER, receipt BLOB NOT NULL,
			PRIMARY KEY(workflow,revision));
		CREATE TRIGGER keep_receipt AFTER INSERT ON commands BEGIN
			INSERT INTO evidence VALUES(new.workflow,
				json_extract(CAST(new.receipt AS TEXT),'$.Revision'), new.receipt);
		END;`)
	if err != nil {
		t.Fatal(err)
	}
	lookup := func(workflow string, revision uint64) (*gotable.CommitRecord, error) {
		var data []byte
		err := db.QueryRow("SELECT receipt FROM evidence WHERE workflow=? AND revision=?", workflow, revision).Scan(&data)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		var record gotable.CommitRecord
		if err := json.Unmarshal(data, &record); err != nil {
			return nil, err
		}
		return &record, nil
	}
	stream, err := pair.StrictCommits("sub", lookup)
	if err != nil {
		t.Fatal(err)
	}
	q := m.CommandRequest{Workflow: "sub", Operation: "bulk", Event: m.EventBulk()}
	p, err := reconcile(t, db, q, true, (*sql.Tx).Commit)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Receipt.ReportCommit(m.Committed, stream); err != nil {
		t.Fatal(err)
	}
	saved, err := pair.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db = openStore(t, path)
	resumed, err := gotable.RestoreMonitorPair(doc, saved, 1)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := resumed.StrictCommits("sub", lookup)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := reconcile(t, db, q, true, (*sql.Tx).Commit)
	if err != nil || replay.Receipt == nil || replay.Plan != nil {
		t.Fatal(replay, err)
	}
	check := func(r m.CommandReceipt, want error, field string) {
		t.Helper()
		err := r.ReportCommit(m.Committed, restarted)
		if !errors.Is(err, want) || (field != "" && !strings.Contains(err.Error(), field+" differs")) {
			t.Fatalf("redelivery %q: got %v, want %v", field, err, want)
		}
		after, err := resumed.Checkpoint()
		if err != nil || !bytes.Equal(saved, after) {
			t.Fatalf("redelivery %q changed checkpoint: %v", field, err)
		}
	}
	check(*replay.Receipt, nil, "")
	for field, change := range map[string]func(*m.CommandReceipt){
		"operation": func(r *m.CommandReceipt) { r.Operation = "other" },
		"source":    func(r *m.CommandReceipt) { r.Before = r.State },
		"event":     func(r *m.CommandReceipt) { r.Event = m.EventCancel().String() },
		"target":    func(r *m.CommandReceipt) { r.State = r.Before },
		"result":    func(r *m.CommandReceipt) { r.Result = "changed" },
		"actions":   func(r *m.CommandReceipt) { r.Actions[0], r.Actions[1] = r.Actions[1], r.Actions[0] },
	} {
		r := *replay.Receipt
		r.Actions = slices.Clone(r.Actions)
		change(&r)
		check(r, gotable.ErrRevisionConflict, field)
	}
	if _, err := db.Exec("DELETE FROM evidence WHERE workflow=? AND revision=1", q.Workflow); err != nil {
		t.Fatal(err)
	}
	check(*replay.Receipt, gotable.ErrUnverifiable, "")
}
