package executor_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	m "example.org/executor/machine"
	store "github.com/franchb/lean-go-fsm/executorsql"
	"github.com/franchb/lean-go-fsm/fsmtest"
	_ "github.com/lib/pq"
)

func journalDB(t *testing.T, dsn string) (*sql.DB, *store.Store) {
	t.Helper()
	driver := "sqlite3"
	if strings.HasPrefix(dsn, "host=/tmp/lean-go-fsm-pg.") {
		driver = "postgres"
	}
	db, err := sql.Open(driver, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	s, err := store.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

func databases(t *testing.T, test func(*testing.T, string)) {
	t.Helper()
	t.Run("SQLite", func(t *testing.T) { test(t, filepath.Join(t.TempDir(), "source.db")+"?_busy_timeout=10000") })
	if dsn := os.Getenv("FSM_POSTGRES_DSN"); dsn != "" {
		if !strings.HasPrefix(dsn, "host=/tmp/lean-go-fsm-pg.") {
			t.Fatal("use a private test cluster")
		}
		t.Run("PostgreSQL", func(t *testing.T) { test(t, dsn) })
	}
}

type journalLocal struct{ tx *sql.Tx }

func (h journalLocal) write(ctx context.Context, name string) error {
	_, err := h.tx.ExecContext(ctx, "INSERT INTO journal_writes(action) VALUES($1)", name)
	return err
}
func (h journalLocal) SuspendAccess(ctx context.Context) error      { return h.write(ctx, "suspend") }
func (h journalLocal) RemoveShares(ctx context.Context) error       { return h.write(ctx, "remove") }
func (h journalLocal) RecordCancellation(ctx context.Context) error { return h.write(ctx, "record") }
func (h journalLocal) RecordConfirmation(ctx context.Context) error { return h.write(ctx, "ack") }

func request(q m.CommandRequest) store.Request {
	return store.Request{Workflow: q.Workflow, Operation: q.Operation, Event: q.Event.String(), Input: q.Input}
}

func stageJournal(ctx context.Context, q m.CommandRequest) store.Stage {
	return func(tx *sql.Tx, name string, revision uint64) (store.Proposal, error) {
		state, err := m.StateByName(name)
		if err != nil {
			return store.Proposal{}, err
		}
		p, err := m.StageCommand(ctx, q, m.CommandEvidence{CanStage: true}, state, revision, journalLocal{tx})
		return store.Proposal{Receipt: (*store.Receipt)(p.Receipt), Payload: q.Input}, err
	}
}

func runJournal(ctx context.Context, s *store.Store, q m.CommandRequest) (store.Result, error) {
	return s.Execute(ctx, request(q), stageJournal(ctx, q))
}

type recipient struct {
	db   *sql.DB
	key  m.DeliveryKey
	stop fsmtest.RecoveryPoint
}

func (h recipient) record(ctx context.Context, method string) error {
	id := fmt.Sprintf("%s/%s/%d", h.key.Workflow, h.key.Operation, h.key.Ordinal)
	if _, err := h.db.ExecContext(ctx, "INSERT INTO provider_attempts(call) VALUES($1)", id+"/"+method); err != nil {
		return err
	}
	if _, err := h.db.ExecContext(ctx, "INSERT INTO provider_applied(id) VALUES($1) ON CONFLICT(id) DO NOTHING", id); err != nil {
		return err
	}
	(&command{id: id, stop: h.stop}).checkpoint(fsmtest.AfterDelivery)
	return nil
}
func (h recipient) NotifyProvider(ctx context.Context) error { return h.record(ctx, "provider") }
func (h recipient) NotifyOwner(ctx context.Context) error    { return h.record(ctx, "owner") }

func deliverJournal(t *testing.T, db *sql.DB, s *store.Store, stop fsmtest.RecoveryPoint) error {
	return s.DeliverNext(t.Context(), "sub", func(p store.Pending) error {
		if string(p.Payload) != "alice" {
			t.Fatal("lost payload")
		}
		_, err := m.EffectPlan(p.Plan).DeliverNext(t.Context(), func(k m.DeliveryKey) m.ExternalHandlers {
			if store.Key(k) != p.Key() {
				t.Fatal(k, p)
			}
			return recipient{db, k, stop}
		})
		return err
	})
}

func journalCommand(id string, event m.Event) m.CommandRequest {
	return m.CommandRequest{Workflow: "sub", Operation: id, Event: event, Input: []byte("alice")}
}

func TestJournalWorker(t *testing.T) {
	dsn := os.Getenv("EXECUTOR_CRASH_DB")
	if dsn == "" {
		return
	}
	db, s := journalDB(t, dsn)
	point := fsmtest.RecoveryPoint(os.Getenv("EXECUTOR_CRASH_POINT"))
	if point == fsmtest.AfterCommit {
		out, err := runJournal(t.Context(), s, journalCommand("first", m.EventBulk()))
		if err != nil || out.Replay || out.Receipt == nil {
			t.Fatal(out, err)
		}
		(&command{id: "first", stop: point}).checkpoint(point)
	}
	t.Fatal(deliverJournal(t, db, s, point))
}

func TestJournal(t *testing.T) { databases(t, testJournal) }
func testJournal(t *testing.T, dsn string) {
	db, s := journalDB(t, dsn)
	ctx := t.Context()
	for _, ddl := range []string{
		"CREATE TABLE journal_writes(action TEXT)",
		"CREATE TABLE provider_attempts(seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,call TEXT)",
		"CREATE TABLE provider_applied(id TEXT PRIMARY KEY)",
	} {
		if !strings.HasPrefix(dsn, "host=") {
			ddl = strings.Replace(ddl, "BIGINT GENERATED ALWAYS AS IDENTITY", "INTEGER", 1)
		}
		if _, err := db.Exec(ddl); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Create(ctx, "sub", m.Initial().String()); err != nil {
		t.Fatal(err)
	}
	bulk := journalCommand("first", m.EventBulk())
	if _, err := s.Execute(ctx, request(bulk), func(tx *sql.Tx, state string, revision uint64) (store.Proposal, error) {
		if _, err := stageJournal(ctx, bulk)(tx, state, revision); err != nil {
			t.Fatal(err)
		}
		return store.Proposal{}, errInjected
	}); !errors.Is(err, errInjected) {
		t.Fatal(err)
	}
	if _, err := s.Lookup(ctx, "sub", "first"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := crashWorker(ctx, dsn, "first", fsmtest.AfterCommit, "TestJournalWorker"); err != nil {
		t.Fatal(err)
	}
	db, s = journalDB(t, dsn)
	t.Run("race", func(t *testing.T) {
		for i := range 2 {
			t.Run(fmt.Sprint(i), func(t *testing.T) {
				t.Parallel()
				_, other := journalDB(t, dsn)
				out, err := runJournal(t.Context(), other, bulk)
				if err != nil || !out.Replay || out.Receipt.Revision != 1 {
					t.Fatal(out, err)
				}
			})
		}
	})
	changed := bulk
	changed.Input = []byte("bob")
	if _, err := runJournal(ctx, s, changed); !errors.Is(err, store.ErrConflict) {
		t.Fatal(err)
	}
	retry := journalCommand("second", m.EventRetry())
	if out, err := runJournal(ctx, s, retry); err != nil || out.Replay || out.Receipt.Revision != 2 {
		t.Fatal(out, err)
	}
	if r, err := s.Revision(ctx, "sub", 1); err != nil || r.ExternalCount != 2 {
		t.Fatal(r, err)
	}
	if err := s.Ack(ctx, store.Key{Workflow: "sub", Operation: "second"}); !errors.Is(err, store.ErrNotHead) {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := crashWorker(ctx, dsn, "first", fsmtest.AfterDelivery, "TestJournalWorker"); err != nil {
		t.Fatal(err)
	}
	db, s = journalDB(t, dsn)
	for _, key := range []store.Key{{Workflow: "sub", Operation: "first"}, {Workflow: "sub", Operation: "first", Ordinal: 1}, {Workflow: "sub", Operation: "second"}} {
		p, err := s.Head(ctx, "sub")
		if err != nil || p.Key() != key {
			t.Fatal(p, err)
		}
		if err = deliverJournal(t, db, s, ""); err != nil {
			t.Fatal(err)
		}
		if err = s.Ack(ctx, key); !errors.Is(err, store.ErrNotHead) {
			t.Fatal(err)
		}
	}
	if _, err := s.Head(ctx, "sub"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	checkJournal(t, db)
}

func checkJournal(t *testing.T, db *sql.DB) {
	var writes, applied int
	err := db.QueryRow("SELECT (SELECT count(*) FROM journal_writes),(SELECT count(*) FROM provider_applied)").Scan(&writes, &applied)
	if err != nil || writes != 4 || applied != 3 {
		t.Fatal(writes, applied, err)
	}
	rows, err := db.Query("SELECT call FROM provider_attempts ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var attempts []string
	for rows.Next() {
		var call string
		if err = rows.Scan(&call); err != nil {
			t.Fatal(err)
		}
		attempts = append(attempts, call)
	}
	if rows.Err() != nil || !slices.Equal(attempts, []string{"sub/first/0/provider", "sub/first/0/provider", "sub/first/1/owner", "sub/second/0/provider"}) {
		t.Fatal(attempts, rows.Err())
	}
}
