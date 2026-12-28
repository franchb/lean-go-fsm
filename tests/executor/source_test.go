package executor_test

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/checkpoint"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

var records = []checkpoint.Occurrence{{Position: 10, ID: 1}, {Position: 20, ID: 2}, {Position: 30, ID: 3}}

func sourceCommand(t checkpoint.Ticket) checkpoint.Command {
	return checkpoint.Command{Stream: "billing/0", Workflow: fmt.Sprintf("account-%d", t.ID), Event: m.EventBulk().String(), Input: []byte("owner=alice")}
}

// Read from the durable table, never from a command proposal.
func sourceLookup(db *sql.DB) func(string, string) (checkpoint.CommandRecord, error) {
	return func(workflow, operation string) (checkpoint.CommandRecord, error) {
		var raw []byte
		err := db.QueryRow("SELECT receipt FROM commands WHERE workflow=? AND operation=?", workflow, operation).Scan(&raw)
		if err != nil {
			return checkpoint.CommandRecord{}, err
		}
		var r m.CommandReceipt
		if err = json.Unmarshal(raw, &r); err != nil {
			return checkpoint.CommandRecord{}, err
		}
		return checkpoint.CommandRecord{Workflow: r.Workflow, Operation: r.Operation, Event: r.Event, Input: r.Input, Committed: r.Revision != 0}, nil
	}
}

func submitSource(t *testing.T, r *checkpoint.Reader, db *sql.DB, pos uint64) checkpoint.Ticket {
	t.Helper()
	ticket, fresh, err := r.Submit(pos)
	if err != nil || !fresh {
		t.Fatal(ticket, err)
	}
	if _, err = db.Exec("UPDATE cursor SET attempt=?", ticket.Attempt); err != nil {
		t.Fatal(err)
	}
	return ticket
}

func writeCursor(db *sql.DB) func(uint64) checkpoint.SaveResult {
	return func(p uint64) checkpoint.SaveResult {
		if _, err := db.Exec("UPDATE cursor SET pos=?", p); err != nil {
			return checkpoint.SaveUnknown
		}
		return checkpoint.SaveConfirmed
	}
}

func submitBulk(t *testing.T, db *sql.DB, ticket checkpoint.Ticket, fresh bool) {
	t.Helper()
	q := sourceCommand(ticket)
	op, err := ticket.Operation(q.Stream)
	if err != nil {
		t.Fatal(err)
	}
	out, err := reconcile(t, db, m.CommandRequest{Workflow: q.Workflow, Operation: op, Event: m.EventBulk(), Input: q.Input}, true, (*sql.Tx).Commit)
	if err != nil || out.Receipt == nil || (out.Plan != nil) != fresh {
		t.Fatal(out, err)
	}
}

// The three records belong to independent workflows. C may finish before B.
func TestSourceWorker(t *testing.T) {
	dir := os.Getenv("EXECUTOR_CRASH_DB")
	if dir == "" {
		return
	}
	source := openStore(t, filepath.Join(dir, "cursor.db"))
	if _, err := source.Exec("CREATE TABLE cursor(pos,attempt);INSERT INTO cursor VALUES(5,0)"); err != nil {
		t.Fatal(err)
	}
	r := checkpoint.New(7, 5, 0)
	if err := r.Batch(records); err != nil {
		t.Fatal(err)
	}
	var pending checkpoint.Ticket
	var writer *sql.DB
	for _, row := range records {
		ticket := submitSource(t, r, source, row.Position)
		q := sourceCommand(ticket)
		db := setupReceipts(t, filepath.Join(dir, q.Workflow))
		if row.Position == 20 {
			pending, writer = ticket, db
			if !r.Receive(ticket, checkpoint.TimedOut) {
				t.Fatal(ticket)
			}
			continue
		}
		submitBulk(t, db, ticket, true)
		if err := r.ConfirmCommand(ticket, q, sourceLookup(db)); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Save(checkpoint.ReadyPrefix, writeCursor(source)); err != nil {
		t.Fatal(err)
	}
	submitBulk(t, writer, pending, true)
	(&command{id: "B", stop: fsmtest.AfterCommit}).checkpoint(fsmtest.AfterCommit)
}

func TestReceiptBackedCheckpoint(t *testing.T) {
	dir := t.TempDir()
	stop, err := crashWorker(t.Context(), dir, "B", fsmtest.AfterCommit, "TestSourceWorker")
	if err != nil || stop.ID != "B" || stop.Point != fsmtest.AfterCommit {
		t.Fatal(stop, err)
	}
	source := openStore(t, filepath.Join(dir, "cursor.db"))
	var saved, attempt uint64
	if err = source.QueryRow("SELECT pos,attempt FROM cursor").Scan(&saved, &attempt); err != nil || saved != 10 || attempt != 3 {
		t.Fatal(saved, attempt, err)
	}
	r := checkpoint.New(7, saved, attempt)
	if err = r.Batch(records[1:]); err != nil {
		t.Fatal(err)
	}
	for _, row := range records[1:] {
		ticket := submitSource(t, r, source, row.Position)
		q := sourceCommand(ticket)
		db := openStore(t, filepath.Join(dir, q.Workflow))
		old := ticket
		old.Attempt = row.ID
		if err = r.ConfirmCommand(old, q, sourceLookup(db)); !errors.Is(err, checkpoint.ErrStaleTicket) {
			t.Fatal(err)
		}
		changed := q
		changed.Input = []byte("owner=bob")
		if err = r.ConfirmCommand(ticket, changed, sourceLookup(db)); !errors.Is(err, checkpoint.ErrCommandMismatch) {
			t.Fatal(err)
		}
		submitBulk(t, db, ticket, false)
		if err = r.ConfirmCommand(ticket, q, sourceLookup(db)); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.Save(checkpoint.WholeBatch, writeCursor(source)); err != nil {
		t.Fatal(err)
	}
	if err = source.QueryRow("SELECT pos FROM cursor").Scan(&saved); err != nil || saved != 30 {
		t.Fatal(saved, err)
	}
	for _, row := range records {
		db := openStore(t, filepath.Join(dir, sourceCommand(checkpoint.Ticket{ID: row.ID}).Workflow))
		var n, changes, revision int
		if err = db.QueryRow("SELECT (SELECT count(*) FROM commands),(SELECT count(*) FROM history),revision FROM subscription").Scan(&n, &changes, &revision); err != nil || n != 1 || changes != 4 || revision != 1 {
			t.Fatal(n, changes, revision, err)
		}
		if p := loadPlan(t, db); p.Next != 0 || len(p.Actions) != 2 {
			t.Fatal(p)
		}
	}
}
