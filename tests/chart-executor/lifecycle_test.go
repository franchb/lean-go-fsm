package transfer_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	m "example.org/chart-executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

func bindTransfer(_, _, action string) fsmtest.ExecutionStep {
	method := strings.TrimPrefix(action, "GoTransfer.Action.")
	switch method {
	case "Open", "Prepare", "Release", "Stop", "Close", "Record":
		return fsmtest.ExecutionStep{Phase: fsmtest.Transactional, Action: method}
	case "Send", "Watch", "NotifyPause":
		return fsmtest.ExecutionStep{Phase: fsmtest.AfterCommitCall, Action: method}
	}
	return fsmtest.ExecutionStep{}
}

func methodName(name string) string { return strings.ToUpper(name[:1]) + name[1:] }

// Read the method log, transaction outcome and new durable writes separately.
// A faulty adapter can return the correct Decision.Actions in all three tests.
func (db *store) observation(before int, out m.Execution, err error) (bool, fsmtest.Execution, error) {
	if err != nil {
		return false, fsmtest.Execution{}, err
	}
	var stored m.State
	if err := json.Unmarshal(db.snapshot, &stored); err != nil {
		return false, fsmtest.Execution{}, err
	}
	if out.State != stored {
		return false, fsmtest.Execution{}, fmt.Errorf("reported %s, stored %s", out.State, stored)
	}
	var steps []fsmtest.ExecutionStep
	for _, name := range db.calls {
		var step fsmtest.ExecutionStep
		switch name {
		case "commit", "rollback":
			step.Phase = fsmtest.RolledBack
			status := m.RolledBack
			if name == "commit" {
				step.Phase, status = fsmtest.Committed, m.Committed
			}
			if out.Commit != status {
				return false, fsmtest.Execution{}, fmt.Errorf("reported commit %v, observed %s", out.Commit, name)
			}
		case "send", "watch", "notifyPause":
			step = fsmtest.ExecutionStep{Phase: fsmtest.AfterCommitCall, Action: methodName(name)}
		default:
			step = fsmtest.ExecutionStep{Phase: fsmtest.Transactional, Action: methodName(name)}
		}
		steps = append(steps, step)
	}
	db.calls = nil
	got := fsmtest.Execution{Attempts: [][]fsmtest.ExecutionStep{steps}}
	for _, name := range db.durable[before:] {
		got.Committed = append(got.Committed, methodName(name))
	}
	return out.Handled, got, nil
}

type omitPrepare struct{ m.LocalHandlers }

func (omitPrepare) Prepare(context.Context) error { return nil }

type sentEarly struct{ m.ExternalHandlers }

func (sentEarly) Send(context.Context) error { return nil }

func (db *store) start(ctx context.Context, mutation string) (m.Execution, error) {
	run := func(ctx context.Context, evaluate func(*m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
		return db.open(ctx, func(saved *m.State, local m.LocalHandlers) (m.Decision, error) {
			if saved == nil && mutation == "omit Prepare" {
				local = omitPrepare{local}
			}
			d, err := evaluate(saved, local)
			if err == nil && saved == nil && mutation == "premature Send" {
				err = db.Send(ctx)
			}
			if err == nil && saved != nil && mutation == "repeat Open" {
				err = local.Open(ctx)
			}
			return d, err
		})
	}
	var external m.ExternalHandlers = db
	if mutation == "premature Send" {
		external = sentEarly{db}
	}
	return m.ExecuteStart(ctx, run, external)
}

func transferAdapter(ctx context.Context, mutation string) fsmtest.LifecycleAdapter {
	db := new(store)
	return fsmtest.LifecycleAdapter{
		Open: func(string) (bool, fsmtest.Execution, error) {
			// Rebuild from committed bytes and writes alone, including history.
			db = &store{snapshot: slices.Clone(db.snapshot), durable: slices.Clone(db.durable)}
			before := len(db.durable)
			out, err := db.start(ctx, mutation)
			return db.observation(before, out, err)
		},
		State: func() (string, error) {
			var stored m.State
			if err := json.Unmarshal(db.snapshot, &stored); err != nil {
				return "", err
			}
			return stored.String(), nil
		},
		Send: func(_, input string) (bool, fsmtest.Execution, error) {
			for _, e := range []m.Event{m.EventSent(), m.EventAgain(), m.EventPause(), m.EventResume()} {
				if e.String() == input {
					before := len(db.durable)
					out, err := m.Execute(ctx, e, db.run, db)
					return db.observation(before, out, err)
				}
			}
			return false, fsmtest.Execution{}, fmt.Errorf("unexpected event %q", input)
		},
	}
}

func TestLifecycleReplay(t *testing.T) {
	for i, path := range []string{"lifecycle.json", "lifecycle-pairs.json"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		spec, err := fsmtest.ParseLifecycle(data, "GoTransfer", "GoTransfer.State.Sending",
			"GoTransfer.Event.Sent", "GoTransfer.Event.Again", "GoTransfer.Event.Pause", "GoTransfer.Event.Resume")
		if err != nil || spec.TestedCommands() != i+1 {
			t.Fatalf("invalid %s: %v", path, err)
		}
		for _, tc := range []struct{ mutation, mismatch string }{
			{"control", ""},
			{"omit Prepare", `command "create" attempt 1 phase transactional occurrence 2`},
			{"premature Send", `command "create" attempt 1 phase afterCommit occurrence 1`},
			{"repeat Open", `command "restore-0" attempt 1 phase transactional occurrence 1`},
		} {
			t.Run(path+"/"+tc.mutation, func(t *testing.T) {
				err := fsmtest.ReplayLifecycle(spec, bindTransfer, func() fsmtest.LifecycleAdapter {
					return transferAdapter(t.Context(), tc.mutation)
				})
				if tc.mismatch == "" && err != nil || tc.mismatch != "" && (err == nil || !strings.Contains(err.Error(), tc.mismatch)) {
					t.Fatalf("expected %q, got %v", tc.mismatch, err)
				}
			})
		}
	}
}
