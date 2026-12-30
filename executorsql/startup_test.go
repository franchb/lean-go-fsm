package executorsql_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	es "github.com/franchb/lean-go-fsm/executorsql"
)

func sqliteStore(t *testing.T) (*sql.DB, *es.Store) {
	t.Helper()
	db, err := sql.Open("sqlite3", filepath.Join(t.TempDir(), "work.db")+"?_busy_timeout=5000")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := es.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

func TestStartupValidationAndLegacyKeys(t *testing.T) {
	_, s := sqliteStore(t)
	ctx := t.Context()
	start := es.Startup{State: "ready", Plan: es.Plan{Workflow: "empty", Operation: es.StartupOperation}}
	for _, change := range []func(*es.Startup){
		func(x *es.Startup) { x.State = "" },
		func(x *es.Startup) { x.Plan.Operation = "other" },
		func(x *es.Startup) { x.Plan.Workflow = "other" },
		func(x *es.Startup) { x.Plan.Next = 1 },
		func(x *es.Startup) { x.Plan.Actions = []string{""} },
	} {
		bad := start
		change(&bad)
		if _, err := s.CreateOrRestore(ctx, "empty", func(*sql.Tx) (es.Startup, error) { return bad, nil }); err == nil {
			t.Fatal(bad)
		}
	}
	if out, err := s.CreateOrRestore(ctx, "empty", func(*sql.Tx) (es.Startup, error) { return start, nil }); err != nil || !out.Created {
		t.Fatal(out, err)
	}
	if _, err := s.Head(ctx, "empty"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "legacy", "started"); err != nil {
		t.Fatal(err)
	}
	out, err := s.CreateOrRestore(ctx, "legacy", func(*sql.Tx) (es.Startup, error) { t.Fatal("repeated entries"); return start, nil })
	if err != nil || out.Created || out.State != "started" {
		t.Fatal(out, err)
	}
	req := es.Request{Workflow: "legacy", Operation: es.StartupOperation, Event: "accept"}
	if _, err := s.Execute(ctx, req, func(tx *sql.Tx, state string, n uint64) (es.Proposal, error) {
		return es.Proposal{Receipt: &es.Receipt{Workflow: req.Workflow, Operation: req.Operation, Event: req.Event, Before: state, State: "done", Revision: n, Actions: []string{"send"}, ExternalCount: 1}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Head(ctx, "legacy")
	if err != nil || p.Revision != 1 || s.Ack(ctx, p.Key()) != nil {
		t.Fatal(p, err)
	}
}
