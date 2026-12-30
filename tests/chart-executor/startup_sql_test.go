package transfer_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	m "example.org/chart-executor/machine"
	es "github.com/franchb/lean-go-fsm/executorsql"
	_ "github.com/lib/pq"
	_ "github.com/mattn/go-sqlite3"
)

func openSQL(t *testing.T, dsn string) (*sql.DB, *es.Store) {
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
	s, err := es.Open(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	return db, s
}

type entryWrites struct {
	m.LocalHandlers
	tx   *sql.Tx
	fail bool
}

func (h entryWrites) Open(ctx context.Context) error {
	_, err := h.tx.ExecContext(ctx, "INSERT INTO startup_writes VALUES('open')")
	return err
}
func (h entryWrites) Prepare(ctx context.Context) error {
	if h.fail {
		return rejected
	}
	_, err := h.tx.ExecContext(ctx, "INSERT INTO startup_writes VALUES('prepare')")
	return err
}

const interrupted = 86

func create(ctx context.Context, s *es.Store, workflow, stop string) (es.Instance, error) {
	return s.CreateOrRestore(ctx, workflow, func(tx *sql.Tx) (es.Startup, error) {
		d, p, err := m.StageStart(ctx, workflow, es.StartupOperation, nil, entryWrites{tx: tx, fail: stop == "fail"})
		if err == nil && stop == "before" {
			os.Exit(interrupted)
		}
		return es.Startup{State: d.State.String(), Plan: es.Plan(p), Payload: []byte("initial")}, err
	})
}

func TestSQLStartupWorker(t *testing.T) {
	dsn, stop := os.Getenv("CHART_SQL_TEST"), os.Getenv("CHART_SQL_STOP")
	if dsn == "" {
		return
	}
	db, s := openSQL(t, dsn)
	if stop == "send" {
		err := s.DeliverNext(t.Context(), "transfer", func(p es.Pending) error {
			if p.Revision != 0 || p.Key().Ordinal != 0 || p.Key().Operation != es.StartupOperation {
				t.Fatal(p)
			}
			if _, err := db.Exec("INSERT INTO sent VALUES($1)", p.Key().Operation); err != nil {
				t.Fatal(err)
			}
			os.Exit(interrupted)
			return nil
		})
		t.Fatal(err)
	}
	out, err := create(t.Context(), s, "transfer", stop)
	if err != nil || !out.Created {
		t.Fatal(out, err)
	}
	os.Exit(interrupted)
}

func stopWorker(t *testing.T, dsn, point string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestSQLStartupWorker$")
	cmd.Env = append(os.Environ(), "CHART_SQL_TEST="+dsn, "CHART_SQL_STOP="+point)
	raw, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != interrupted {
		t.Fatalf("%s: %v %s", point, err, raw)
	}
}

func TestSQLChartCreation(t *testing.T) {
	t.Run("SQLite", func(t *testing.T) { testStartup(t, filepath.Join(t.TempDir(), "transfer.db")+"?_busy_timeout=10000") })
	if dsn := os.Getenv("FSM_POSTGRES_DSN"); dsn != "" {
		if !strings.HasPrefix(dsn, "host=/tmp/lean-go-fsm-pg.") {
			t.Fatal("expected a private test cluster")
		}
		t.Run("PostgreSQL", func(t *testing.T) { testStartup(t, dsn) })
	}
}

func testStartup(t *testing.T, dsn string) {
	ctx := t.Context()
	db, s := openSQL(t, dsn)
	if _, err := db.Exec("CREATE TABLE startup_writes(name TEXT); CREATE TABLE sent(id TEXT PRIMARY KEY)"); err != nil {
		t.Fatal(err)
	}
	if _, err := create(ctx, s, "transfer", "fail"); !errors.Is(err, rejected) {
		t.Fatal(err)
	}
	stopWorker(t, dsn, "before")
	verifyWrites(t, db, 0)
	stopWorker(t, dsn, "after")
	verifyWrites(t, db, 1)
	first, err := create(ctx, s, "transfer", "fail")
	if err != nil || first.Created || first.Revision != 0 || first.State != m.Initial().String() {
		t.Fatal(first, err)
	}
	if _, err := s.Revision(ctx, "transfer", 0); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	next := commitSent(t, s)
	if err := s.Ack(ctx, es.Key{Workflow: "transfer", Operation: "sent"}); !errors.Is(err, es.ErrNotHead) {
		t.Fatal(err)
	}
	stopWorker(t, dsn, "send")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	db, s = openSQL(t, dsn)
	restored, err := create(ctx, s, "transfer", "fail")
	if err != nil || restored.Created || restored.State != next || restored.Revision != 1 {
		t.Fatal(restored, err)
	}
	verifyDelivery(t, db, s)
	verifyWrites(t, db, 1)
	raceCreators(t, dsn)
	verifyWrites(t, db, 2)
}

func commitSent(t *testing.T, s *es.Store) string {
	t.Helper()
	ctx := t.Context()
	req := es.Request{Workflow: "transfer", Operation: es.StartupOperation, Event: m.EventSent().String()}
	if _, err := s.Execute(ctx, req, func(*sql.Tx, string, uint64) (es.Proposal, error) {
		t.Fatal("reserved key used")
		return es.Proposal{}, nil
	}); !errors.Is(err, es.ErrConflict) {
		t.Fatal(err)
	}
	req.Operation = "sent"
	out, err := s.Execute(ctx, req, func(tx *sql.Tx, name string, revision uint64) (es.Proposal, error) {
		state, err := m.StateByName(name)
		if err != nil {
			return es.Proposal{}, err
		}
		q := m.CommandRequest{Workflow: req.Workflow, Operation: req.Operation, Event: m.EventSent()}
		p, err := m.StageCommand(ctx, q, m.CommandEvidence{CanStage: true}, state, revision, nil)
		return es.Proposal{Receipt: (*es.Receipt)(p.Receipt)}, err
	})
	if err != nil || out.Receipt == nil || out.Receipt.Revision != 1 {
		t.Fatal(out, err)
	}
	return out.Receipt.State
}

func verifyDelivery(t *testing.T, db *sql.DB, s *es.Store) {
	t.Helper()
	ctx := t.Context()
	for i, action := range []m.Action{m.ActionSend(), m.ActionWatch()} {
		err := s.DeliverNext(ctx, "transfer", func(p es.Pending) error {
			if p.Revision != uint64(i) || p.Plan.Actions[p.Plan.Next] != action.String() {
				t.Fatal(p)
			}
			if i == 0 && (string(p.Payload) != "initial" || p.Key().Operation != es.StartupOperation) {
				t.Fatal(p)
			}
			_, err := db.Exec("INSERT INTO sent VALUES($1) ON CONFLICT(id) DO NOTHING", p.Key().Operation)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Ack(ctx, es.Key{Workflow: "transfer", Operation: es.StartupOperation}); !errors.Is(err, es.ErrNotHead) {
			t.Fatal(err)
		}
	}
	if _, err := s.Head(ctx, "transfer"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	var applied int
	if err := db.QueryRow("SELECT COUNT(*) FROM sent").Scan(&applied); err != nil || applied != 2 {
		t.Fatal(applied, err)
	}
}

func verifyWrites(t *testing.T, db *sql.DB, n int) {
	t.Helper()
	for _, name := range []string{"open", "prepare"} {
		var got int
		if err := db.QueryRow("SELECT count(*) FROM startup_writes WHERE name=$1", name).Scan(&got); err != nil || got != n {
			t.Fatal(name, got, err)
		}
	}
}

func raceCreators(t *testing.T, dsn string) {
	var winners atomic.Int32
	t.Run("creators", func(t *testing.T) {
		for _, id := range []string{"A", "B"} {
			_, client := openSQL(t, dsn)
			t.Run(id, func(t *testing.T) {
				t.Parallel()
				out, err := create(t.Context(), client, "race", "")
				if err != nil || out.State != m.Initial().String() {
					t.Fatal(out, err)
				}
				if out.Created {
					winners.Add(1)
				}
			})
		}
	})
	if winners.Load() != 1 {
		t.Fatal("creation count", winners.Load())
	}
}
