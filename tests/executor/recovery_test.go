package executor_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

const interrupted = 86

func (c *command) checkpoint(point fsmtest.RecoveryPoint) {
	if c.stop == point {
		// Terminate without unwinding, including while the transaction is open.
		if err := json.NewEncoder(os.Stdout).Encode(fsmtest.Interruption{ID: c.id, Point: point}); err != nil {
			panic(err)
		}
		os.Exit(interrupted)
	}
}

func TestCrashWorker(t *testing.T) {
	path := os.Getenv("EXECUTOR_CRASH_DB")
	if path == "" {
		return
	}
	c := command{db: openStore(t, path), id: os.Getenv("EXECUTOR_CRASH_ID"), stop: fsmtest.RecoveryPoint(os.Getenv("EXECUTOR_CRASH_POINT"))}
	out, err := m.Execute(t.Context(), m.EventCancel(), c.run, &c)
	t.Fatalf("worker returned a reply before interruption: %+v, %v", out, err)
}

func crashWorker(ctx context.Context, path, id string, p fsmtest.RecoveryPoint, worker string) (fsmtest.Interruption, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^"+worker+"$")
	cmd.Env = append(os.Environ(), "EXECUTOR_CRASH_DB="+path, "EXECUTOR_CRASH_ID="+id, "EXECUTOR_CRASH_POINT="+string(p))
	raw, err := cmd.CombinedOutput()
	var stop fsmtest.Interruption
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != interrupted {
		return stop, fmt.Errorf("worker exit %v: %s", err, raw)
	}
	if err := json.Unmarshal(raw, &stop); err != nil {
		return stop, err
	}
	stop.Client = fsmtest.ClientOutcome{Failure: "no reply"}
	return stop, nil
}

func durable(db *sql.DB) (fsmtest.RecoveryObservation, error) {
	var state string
	var count int
	var actions, attempts logEntries
	err := db.QueryRow(`SELECT state,
		(SELECT count(*) FROM delivered),
		(SELECT json_group_array(action ORDER BY rowid) FROM history),
		(SELECT json_group_array(id||'/'||action ORDER BY rowid) FROM attempts)
		FROM subscription`).Scan(&state, &count, &actions, &attempts)
	return fsmtest.RecoveryObservation{
		Observation: fsmtest.Observation{State: state, Actions: actions}, Attempts: attempts,
		Details: map[string]string{"deliveries": strconv.Itoa(count)},
	}, err
}

func recoverCancel(t *testing.T) fsmtest.RecoveryAdapter {
	path := filepath.Join(t.TempDir(), "cancel.db")
	db := setup(t, path)
	return fsmtest.RecoveryAdapter{
		Observe: func() (fsmtest.RecoveryObservation, error) { return durable(db) },
		Interrupt: func(id, event string, p fsmtest.RecoveryPoint) (fsmtest.Interruption, error) {
			if event != m.EventCancel().String() {
				return fsmtest.Interruption{}, fmt.Errorf("unknown command %q", event)
			}
			if err := db.Close(); err != nil {
				return fsmtest.Interruption{}, err
			}
			return crashWorker(t.Context(), path, id, p, "TestCrashWorker")
		},
		Restart: func() error { db = openStore(t, path); return db.Ping() },
		Retry: func(id, event string) (fsmtest.ClientOutcome, error) {
			var client fsmtest.ClientOutcome
			if event != m.EventCancel().String() {
				return client, fmt.Errorf("unexpected retry %q", event)
			}
			status, err := state(db)
			if err != nil {
				return client, err
			}
			// Resume a pending cancellation with the model's post-commit-only
			// event. A rolled-back request must run its full plan again.
			e := m.EventCancel()
			if status == m.StateCancelling().String() {
				e = m.EventRetry()
			}
			c := command{db: db, id: id}
			out, err := m.Execute(t.Context(), e, c.run, &c)
			if out.Handled && out.Commit == m.Committed && err == nil {
				client.Reply = "accepted"
			}
			return client, err
		},
	}
}

func TestCrashRecovery(t *testing.T) {
	notify := "A/NotifyProvider"
	initial := fsmtest.RecoveryObservation{Observation: fsmtest.Observation{State: active.state}, Details: map[string]string{"deliveries": "0"}}
	pending := func(attempts ...string) fsmtest.RecoveryObservation {
		n := "0"
		if len(attempts) > 0 {
			n = "1"
		}
		return fsmtest.RecoveryObservation{
			Observation: fsmtest.Observation{State: cancelling(0).state, Actions: cancelActions},
			Details:     map[string]string{"deliveries": n}, Attempts: attempts,
		}
	}
	for _, tc := range []struct {
		point           fsmtest.RecoveryPoint
		reopened, final fsmtest.RecoveryObservation
	}{
		{fsmtest.BeforeCommit, initial, pending(notify)},
		{fsmtest.AfterCommit, pending(), pending(notify)},
		{fsmtest.AfterDelivery, pending(notify), pending(notify, notify)},
	} {
		t.Run(string(tc.point), func(t *testing.T) {
			want := fsmtest.RecoveryCase{
				ID: "A", Event: m.EventCancel().String(), Point: tc.point,
				Initial: initial, Interrupted: fsmtest.ClientOutcome{Failure: "no reply"}, Reopened: tc.reopened,
				Retried: fsmtest.ClientOutcome{Reply: "accepted"}, Final: tc.final,
			}
			if err := fsmtest.CheckRecovery(want, recoverCancel(t)); err != nil {
				t.Fatal(err)
			}
		})
	}
}
