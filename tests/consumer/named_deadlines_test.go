package consumer_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	"github.com/franchb/lean-go-fsm/examples/upload"
	machine "github.com/franchb/lean-go-fsm/examples/upload/machine"
	"github.com/franchb/lean-go-fsm/sqlitedeadline"
	"github.com/franchb/lean-go-fsm/sqliteoutbox"
)

// The worker persists its upload, owner handles, and effects alongside the timers.
// Its clock is measured in seconds since a fixed epoch shared by every process.
type timedUpload struct {
	Session       upload.Session
	Live, Waiting sqlitedeadline.Owner
	Version       int64
}

type uploadTimers struct {
	q   *sqliteoutbox.Queue[string]
	now uint64
}

const uploadID = "upload/17"

func openTimers(t *testing.T, path string, now uint64) *uploadTimers {
	t.Helper()
	q, err := sqliteoutbox.Open(path, "uploads", func(kind string, _ []byte) (string, error) {
		return kind, nil
	}, sqliteoutbox.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { q.Close() })
	err = q.Transaction(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec("CREATE TABLE IF NOT EXISTS uploads(id TEXT PRIMARY KEY, snapshot BLOB NOT NULL)"); err != nil {
			return err
		}
		return sqlitedeadline.Install(t.Context(), tx)
	})
	if err != nil {
		t.Fatal(err)
	}
	return &uploadTimers{q, now}
}

func (w *uploadTimers) create(ctx context.Context) error {
	return w.q.Transaction(ctx, func(tx *sql.Tx) error {
		session, _ := upload.Start()
		parent, err := sqlitedeadline.Enter(ctx, tx, uploadID, "Live")
		if err != nil {
			return err
		}
		if _, err = sqlitedeadline.Arm(ctx, tx, parent, "expiry", w.now+30); err != nil {
			return err
		}
		data, err := json.Marshal(timedUpload{Session: session, Live: parent})
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO uploads VALUES (?,?)", uploadID, data)
		return err
	})
}

func loadTimed(ctx context.Context, tx *sql.Tx) (timedUpload, error) {
	var s timedUpload
	var data []byte
	if err := tx.QueryRowContext(ctx, "SELECT snapshot FROM uploads WHERE id=?", uploadID).Scan(&data); err != nil {
		return s, err
	}
	err := json.Unmarshal(data, &s)
	return s, err
}

func (w *uploadTimers) advance(ctx context.Context, tx *sql.Tx, s timedUpload, input machine.Input) error {
	next, actions := s.Session.Apply(input)
	var effects []sqliteoutbox.Effect
	for _, a := range actions {
		switch a {
		case machine.ActionArmTimer():
			owner, err := sqlitedeadline.Enter(ctx, tx, uploadID, "AwaitingAck")
			if err != nil {
				return err
			}
			s.Waiting = owner
			if _, err := sqlitedeadline.Arm(ctx, tx, owner, "retry", w.now+10); err != nil {
				return err
			}
		case machine.ActionCancelTimer():
			if err := sqlitedeadline.Exit(ctx, tx, s.Waiting); err != nil {
				return err
			}
			s.Waiting = sqlitedeadline.Owner{}
		default:
			effects = append(effects, sqliteoutbox.Effect{Kind: a.String(), Payload: []byte("{}")})
		}
	}
	if machine.InState(s.Session.State, machine.NodeLive()) && !machine.InState(next.State, machine.NodeLive()) {
		if err := sqlitedeadline.Exit(ctx, tx, s.Live); err != nil {
			return err
		}
		s.Live = sqlitedeadline.Owner{}
	}
	s.Session = next
	s.Version++
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "UPDATE uploads SET snapshot=? WHERE id=?", data, uploadID); err != nil {
		return err
	}
	return w.q.Enqueue(ctx, tx, uploadID, s.Version, effects)
}

func (w *uploadTimers) dispatch(ctx context.Context, input machine.Input) error {
	return w.q.Transaction(ctx, func(tx *sql.Tx) error {
		s, err := loadTimed(ctx, tx)
		if err != nil {
			return err
		}
		return w.advance(ctx, tx, s, input)
	})
}

func (w *uploadTimers) callback(ctx context.Context, token sqlitedeadline.Token) (bool, error) {
	var fired bool
	err := w.q.Transaction(ctx, func(tx *sql.Tx) error {
		var err error
		fired, err = sqlitedeadline.Consume(ctx, tx, token, w.now)
		if err != nil || !fired {
			return err
		}
		s, err := loadTimed(ctx, tx)
		if err != nil {
			return err
		}
		switch token.Name {
		case "expiry":
			return w.advance(ctx, tx, s, machine.InputCancel())
		case "retry":
			return w.advance(ctx, tx, s, machine.InputTimeout(s.Session.Data.Attempt))
		default:
			return errors.New("unknown timer")
		}
	})
	return fired && err == nil, err
}

func (w *uploadTimers) next(t *testing.T, name string, due uint64) sqlitedeadline.Token {
	t.Helper()
	var p sqlitedeadline.Pending
	var found bool
	err := w.q.Transaction(t.Context(), func(tx *sql.Tx) error {
		var err error
		p, found, err = sqlitedeadline.Next(t.Context(), tx, uploadID)
		return err
	})
	if err != nil || found != (name != "") || p.Token.Name != name || p.Due != due {
		t.Fatalf("pending %+v found=%v err=%v, want %q due %d", p, found, err, name, due)
	}
	return p.Token
}

func (w *uploadTimers) checkCallback(t *testing.T, token sqlitedeadline.Token, now uint64, want bool) {
	t.Helper()
	w.now = now
	if got, err := w.callback(t.Context(), token); err != nil || got != want {
		t.Fatalf("callback %+v at %d = %v, %v; want %v", token, now, got, err, want)
	}
}

func (w *uploadTimers) checkState(t *testing.T, node machine.Node, intents ...machine.Action) {
	t.Helper()
	err := w.q.Transaction(t.Context(), func(tx *sql.Tx) error {
		s, err := loadTimed(t.Context(), tx)
		if err != nil {
			return err
		}
		if !machine.InState(s.Session.State, node) {
			t.Fatalf("at %v, want %v", s.Session.State, node)
		}
		rows, err := tx.Query("SELECT kind FROM outbox ORDER BY version,action_index")
		if err != nil {
			return err
		}
		defer rows.Close()
		var got []string
		for rows.Next() {
			var kind string
			if err := rows.Scan(&kind); err != nil {
				return err
			}
			got = append(got, kind)
		}
		if !slices.EqualFunc(got, intents, func(kind string, action machine.Action) bool { return kind == action.String() }) {
			t.Fatalf("intents %v, want %v", got, intents)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
}

func seedTimers(t *testing.T) (string, *uploadTimers, sqlitedeadline.Token, sqlitedeadline.Token) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "workflow.sqlite")
	w := openTimers(t, path, 0)
	if err := w.create(t.Context()); err != nil {
		t.Fatal(err)
	}
	parent := w.next(t, "expiry", 30)
	for _, input := range []machine.Input{machine.InputBegin(7), machine.InputSent(1)} {
		if err := w.dispatch(t.Context(), input); err != nil {
			t.Fatal(err)
		}
	}
	return path, w, parent, w.next(t, "retry", 10)
}

func TestNamedWorkflowDeadlines(t *testing.T) {
	const crashWorker = "FSM_NAMED_DEADLINE_CRASH_WORKER"
	if path := os.Getenv(crashWorker); path != "" {
		w := openTimers(t, path, 10)
		w.checkCallback(t, w.next(t, "retry", 10), 10, true)
		os.Exit(0) // Lose the reply immediately after commit without closing the database.
	}

	t.Run("restart and lose committed reply", func(t *testing.T) {
		path, w, parent, child := seedTimers(t)
		if err := w.q.Close(); err != nil {
			t.Fatal(err)
		}
		w = openTimers(t, path, 4)
		if w.next(t, "retry", 10) != child {
			t.Fatal("restart changed the child token")
		}
		w.checkCallback(t, child, 4, false)
		w.checkCallback(t, child, 9, false)
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestNamedWorkflowDeadlines$")
		cmd.Env = append(os.Environ(), crashWorker+"="+path)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("worker: %s: %v", out, err)
		}
		w.checkCallback(t, child, 10, false)
		w.checkState(t, machine.NodeSending(), machine.ActionSendPart(), machine.ActionSendPart())
		if w.next(t, "expiry", 30) != parent {
			t.Fatal("child expiry changed the parent token")
		}
		w.checkCallback(t, parent, 29, false)
		w.checkCallback(t, parent, 30, true)
		w.checkCallback(t, parent, 31, false)
		w.checkState(t, machine.NodeCancelled(), machine.ActionSendPart(), machine.ActionSendPart(), machine.ActionAbandon())
		w.next(t, "", 0)
	})

	t.Run("exit and reenter child", func(t *testing.T) {
		_, w, parent, old := seedTimers(t)
		w.now = 4
		for _, input := range []machine.Input{machine.InputPause(), machine.InputResume(2)} {
			if err := w.dispatch(t.Context(), input); err != nil {
				t.Fatal(err)
			}
		}
		current := w.next(t, "retry", 14)
		if old.Owner == current.Owner {
			t.Fatal("child reentry reused the activation")
		}
		err := w.q.Transaction(t.Context(), func(tx *sql.Tx) error {
			ctx := t.Context()
			if err := sqlitedeadline.Exit(ctx, tx, old.Owner); err != nil {
				return err
			}
			if err := sqlitedeadline.Cancel(ctx, tx, old.Owner, "retry"); err != nil {
				return err
			}
			_, err := sqlitedeadline.Arm(ctx, tx, old.Owner, "retry", 10)
			if !errors.Is(err, sqlitedeadline.ErrInactive) {
				t.Fatalf("arm retired owner: %v", err)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		w.checkCallback(t, old, 10, false)
		w.checkCallback(t, old, 14, false)
		w.checkCallback(t, current, 14, true)
		w.checkCallback(t, current, 14, false)
		if w.next(t, "expiry", 30) != parent {
			t.Fatal("child reentry changed the parent token")
		}
		w.checkCallback(t, parent, 30, true)
		w.checkState(t, machine.NodeCancelled(), machine.ActionSendPart(), machine.ActionSendPart(), machine.ActionAbandon())
	})

	t.Run("overdue on reopen with rollback", func(t *testing.T) {
		path, w, parent, child := seedTimers(t)
		if err := w.q.Close(); err != nil {
			t.Fatal(err)
		}
		w = openTimers(t, path, 36)
		if _, err := w.q.DB().Exec("CREATE TRIGGER fail_intent BEFORE INSERT ON outbox BEGIN SELECT RAISE(ABORT,'disk failure'); END"); err != nil {
			t.Fatal(err)
		}
		if fired, err := w.callback(t.Context(), child); err == nil || fired {
			t.Fatalf("failed save: fired=%t, err=%v", fired, err)
		}
		w.checkState(t, machine.NodeAwaitingAck(), machine.ActionSendPart())
		if w.next(t, "retry", 10) != child {
			t.Fatal("rollback lost timer")
		}
		if _, err := w.q.DB().Exec("DROP TRIGGER fail_intent"); err != nil {
			t.Fatal(err)
		}
		w.checkCallback(t, parent, 36, false) // older child is due first
		w.checkCallback(t, child, 36, true)
		w.checkCallback(t, parent, 36, true)
		w.checkState(t, machine.NodeCancelled(), machine.ActionSendPart(), machine.ActionSendPart(), machine.ActionAbandon())
	})
}

func TestNamedDeadlineArmOrder(t *testing.T) {
	path, w, parent, old := seedTimers(t)
	var first, second, superseded sqlitedeadline.Token
	const due = math.MaxUint64
	err := w.q.Transaction(t.Context(), func(tx *sql.Tx) error {
		ctx := t.Context()
		if err := sqlitedeadline.Cancel(ctx, tx, parent.Owner, "expiry"); err != nil {
			return err
		}
		if _, err := sqlitedeadline.Arm(ctx, tx, old.Owner, "scratch", 1); err != nil {
			return err
		}
		if err := sqlitedeadline.Cancel(ctx, tx, old.Owner, "scratch"); err != nil {
			return err
		}
		var err error
		first, err = sqlitedeadline.Arm(ctx, tx, old.Owner, "z-first", due)
		if err != nil {
			return err
		}
		superseded, err = sqlitedeadline.Arm(ctx, tx, old.Owner, "retry", due)
		if err != nil {
			return err
		}
		second, err = sqlitedeadline.Arm(ctx, tx, old.Owner, "retry", due)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.q.Close(); err != nil {
		t.Fatal(err)
	}
	w = openTimers(t, path, due)
	if w.next(t, "z-first", due) != first {
		t.Fatal("tie order changed across restart")
	}
	err = w.q.Transaction(t.Context(), func(tx *sql.Tx) error {
		ctx := t.Context()
		for _, call := range []struct {
			token sqlitedeadline.Token
			now   uint64
			want  bool
		}{
			{first, due - 1, false}, {second, due, false}, {first, due, true}, {old, due, false}, {superseded, due, false},
			{parent, due, false}, {second, due, true}, {second, due, false},
		} {
			got, err := sqlitedeadline.Consume(ctx, tx, call.token, call.now)
			if err != nil {
				return err
			}
			if got != call.want {
				t.Fatalf("callback %+v: got %t", call, got)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	w.next(t, "", 0)
}

func TestNamedDeadlineConcurrentCallback(t *testing.T) {
	path, w, parent, child := seedTimers(t)
	w.now = 10
	other := openTimers(t, path, 10)
	type result struct {
		fired bool
		err   error
	}
	start := make(chan struct{})
	results := make(chan result, 2)
	for _, worker := range []*uploadTimers{w, other} {
		go func() {
			<-start
			fired, err := worker.callback(t.Context(), child)
			results <- result{fired, err}
		}()
	}
	close(start)
	n := 0
	for range 2 {
		r := <-results
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.fired {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("racing callbacks fired %d times", n)
	}
	if w.next(t, "expiry", 30) != parent {
		t.Fatal("racing callbacks changed the parent")
	}
	w.checkState(t, machine.NodeSending(), machine.ActionSendPart(), machine.ActionSendPart())
}
