package executor_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"

	m "example.org/executor/machine"
	cp "github.com/franchb/lean-go-fsm/checkpoint"
	"github.com/franchb/lean-go-fsm/checkpoint/sqlstore"
	store "github.com/franchb/lean-go-fsm/executorsql"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

const partition = "final/0"

func sourceRequest(t *testing.T, ticket cp.Ticket) (m.CommandRequest, cp.Command) {
	t.Helper()
	op, err := ticket.Operation(partition)
	if err != nil {
		t.Fatal(err)
	}
	q := journalCommand(op, m.EventBulk())
	q.Workflow = "final-" + sourceCommand(ticket).Workflow
	if ticket.Position == 20 {
		q.Event = m.EventRetry()
	}
	return q, cp.Command{Stream: partition, Workflow: q.Workflow, Event: q.Event.String(), Input: q.Input}
}

func terminalRetry(q store.Request, state string, revision uint64) string {
	if state == m.StateActive().String() && revision == 0 && q.Event == m.EventRetry().String() {
		return "never-started"
	}
	return ""
}

func TestRejectWorker(t *testing.T) {
	dsn := os.Getenv("EXECUTOR_CRASH_DB")
	if dsn == "" {
		return
	}
	_, s := journalDB(t, dsn)
	q, _ := sourceRequest(t, cp.Ticket{Generation: 7, Position: 20, ID: 2})
	// The rejection commits. The source worker loses its reply before it
	// can present evidence or update its cursor.
	result, err := s.ExecuteWithPolicy(t.Context(), request(q), stageJournal(t.Context(), q), terminalRetry)
	if err != nil || result.Replay || result.Receipt != nil || result.Rejection == nil {
		t.Fatal(result, err)
	}
	(&command{id: q.Operation, stop: fsmtest.AfterCommit}).checkpoint(fsmtest.AfterCommit)
}

func startSource(t *testing.T, ctx context.Context, db *sql.DB, s *store.Store) *sqlstore.Session {
	t.Helper()
	if err := sqlstore.Init(ctx, db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("CREATE TABLE IF NOT EXISTS journal_writes(action TEXT)"); err != nil {
		t.Fatal(err)
	}
	reader, err := sqlstore.Claim(ctx, db, partition, 7, 5)
	if err != nil {
		t.Fatal(err)
	}
	if err = reader.Batch(records); err != nil {
		t.Fatal(err)
	}
	for _, row := range records {
		ticket, fresh, err := reader.Submit(ctx, row.Position)
		if err != nil || !fresh {
			t.Fatal(ticket, err)
		}
		q, expected := sourceRequest(t, ticket)
		if err = s.Create(ctx, q.Workflow, m.Initial().String()); err != nil {
			t.Fatal(err)
		}
		out, err := runJournal(ctx, s, q)
		if err != nil {
			t.Fatal(err)
		}
		err = reader.ConfirmOutcome(ticket, expected, s.Outcomes(ctx, terminalRetry))
		if row.Position == 20 {
			if !errors.Is(err, sql.ErrNoRows) || out.Receipt != nil || out.Rejection != nil {
				t.Fatal(out, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
	if err = reader.Save(ctx, cp.ReadyPrefix); err != nil {
		t.Fatal(err)
	}
	if p, ok := reader.Saved(); !ok || p != 10 {
		t.Fatal(p, ok)
	}
	return reader
}

func TestFinalRejection(t *testing.T) { databases(t, testFinalRejection) }

func testFinalRejection(t *testing.T, dsn string) {
	if strings.HasPrefix(dsn, "host=") {
		admin, _ := journalDB(t, dsn)
		if _, err := admin.Exec("CREATE SCHEMA final_rejections"); err != nil {
			t.Fatal(err)
		}
		dsn += " search_path=final_rejections"
	}
	ctx := t.Context()
	db, s := journalDB(t, dsn)
	old := startSource(t, ctx, db, s)
	if _, err := crashWorker(ctx, dsn, "middle", fsmtest.AfterCommit, "TestRejectWorker"); err != nil {
		t.Fatal(err)
	}
	nextDB, next := journalDB(t, dsn)
	current, err := sqlstore.Claim(ctx, nextDB, partition, 7, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err = current.Batch(records[1:]); err != nil {
		t.Fatal(err)
	}
	stale := cp.Ticket{Generation: 7, Position: 20, ID: 2, Attempt: 2}
	q, expected := sourceRequest(t, stale)
	if err = current.ConfirmOutcome(stale, expected, next.Outcomes(ctx, terminalRetry)); !errors.Is(err, cp.ErrStaleTicket) {
		t.Fatal(err)
	}
	if err = old.ConfirmOutcome(stale, expected, s.Outcomes(ctx, terminalRetry)); err != nil {
		t.Fatal(err)
	}
	if err = old.Save(ctx, cp.WholeBatch); !errors.Is(err, sqlstore.ErrFenced) {
		t.Fatal(err)
	}
	for _, row := range records[1:] {
		ticket, fresh, err := current.Submit(ctx, row.Position)
		if err != nil || !fresh {
			t.Fatal(ticket, err)
		}
		_, cmd := sourceRequest(t, ticket)
		if row.Position == 20 {
			if err := current.ConfirmOutcome(ticket, cmd, next.Outcomes(ctx, nil)); !errors.Is(err, store.ErrUnauthorized) {
				t.Fatal(err)
			}
		}
		wrong := cmd
		wrong.Input = []byte("different")
		if err = current.ConfirmOutcome(ticket, wrong, next.Outcomes(ctx, terminalRetry)); !errors.Is(err, cp.ErrCommandMismatch) {
			t.Fatal(err)
		}
		if err = current.ConfirmOutcome(ticket, cmd, next.Outcomes(ctx, terminalRetry)); err != nil {
			t.Fatal(err)
		}
	}
	if err = current.Save(ctx, cp.WholeBatch); err != nil {
		t.Fatal(err)
	}
	if p, ok := current.Saved(); !ok || p != 30 {
		t.Fatal(p, ok)
	}
	verifyFinal(t, next, q)
}

func verifyFinal(t *testing.T, s *store.Store, q m.CommandRequest) {
	t.Helper()
	ctx := t.Context()
	if _, err := s.Head(ctx, q.Workflow); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	// A different operation enables Retry. Its original ID stays rejected.
	start := journalCommand("begin", m.EventBulk())
	start.Workflow = q.Workflow
	out, err := runJournal(ctx, s, start)
	if err != nil || out.Receipt.Revision != 1 {
		t.Fatal(out, err)
	}
	replay, err := runJournal(ctx, s, q)
	if err != nil || !replay.Replay || replay.Receipt != nil || replay.Rejection == nil ||
		replay.Rejection.Reason != "never-started" || replay.Rejection.State != m.Initial().String() || replay.Rejection.Revision != 0 {
		t.Fatal(replay, err)
	}
	if _, err = s.Revision(ctx, q.Workflow, 2); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	q.Input = []byte("bob")
	if _, err = runJournal(ctx, s, q); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
}
