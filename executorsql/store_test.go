package executorsql_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/franchb/lean-go-fsm/executorsql"
	_ "github.com/mattn/go-sqlite3"
)

func TestEmptyAndRepeatedPlans(t *testing.T) {
	ctx := t.Context()
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	s, err := executorsql.Open(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Create(ctx, "order", "active"); err != nil {
		t.Fatal(err)
	}
	req := executorsql.Request{Workflow: "order", Operation: "silent", Event: "accept"}
	var count int
	stage := func(tx *sql.Tx, state string, n uint64) (executorsql.Proposal, error) {
		count++
		r := &executorsql.Receipt{Workflow: req.Workflow, Operation: req.Operation, Event: req.Event,
			Before: state, State: "done", Revision: n}
		if req.Operation == "repeat" {
			r.Actions = []string{"save", "send", "send"}
			r.ExternalCount = 2
		}
		if req.Operation == "invalid" {
			r.Revision++
		}
		return executorsql.Proposal{Receipt: r}, nil
	}
	if _, err = s.Execute(ctx, req, stage); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Head(ctx, "order"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	req.Operation = "invalid"
	if _, err = s.Execute(ctx, req, stage); !errors.Is(err, executorsql.ErrConflict) {
		t.Fatal(err)
	}
	req.Operation = "repeat"
	if out, err := s.Execute(ctx, req, stage); err != nil || out.Receipt.Revision != 2 || out.Receipt.Before != "done" {
		t.Fatal(out, err)
	}
	if out, err := s.Execute(ctx, req, stage); err != nil || !out.Replay || count != 3 {
		t.Fatal(out, err, count)
	}
	failed := errors.New("lost response")
	if err := s.DeliverNext(ctx, "order", func(executorsql.Pending) error { return failed }); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	for i := range 2 {
		head, err := s.Head(ctx, "order")
		if err != nil || head.Plan.Next != i || head.Plan.Actions[i] != "send" {
			t.Fatal(head, err)
		}
		if err = s.Ack(ctx, head.Key()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = s.Head(ctx, "order"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err = s.DeliverNext(ctx, "order", func(executorsql.Pending) error { t.Fatal("unexpected call"); return nil }); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
}
