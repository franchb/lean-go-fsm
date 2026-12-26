package executor_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"

	m "example.org/executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

func TestMissingMethod(t *testing.T) {
	log, err := exec.CommandContext(t.Context(), "go", "build", "./testdata/incomplete.go").CombinedOutput()
	if err == nil || !strings.Contains(string(log), "missing method RecordConfirmation") {
		t.Fatalf("expected missing method: %v\n%s", err, log)
	}
}

func bind(id, _, action string) fsmtest.ExecutionStep {
	name := strings.TrimPrefix(action, "GoCancellation.Action.")
	step := fsmtest.ExecutionStep{Action: name, Args: []string{id}}
	switch name {
	case "SuspendAccess", "RemoveShares", "RecordCancellation", "RecordConfirmation":
		step.Phase = fsmtest.Transactional
	case "NotifyProvider", "NotifyOwner":
		step.Phase = fsmtest.AfterCommitCall
	}
	return step
}

func TestReplay(t *testing.T) {
	events := []m.Event{m.EventCancel(), m.EventRetry(), m.EventAck(), m.EventBulk()}
	var names []string
	for _, event := range events {
		names = append(names, event.String())
	}
	for i, path := range []string{"singles.json", "pairs.json"} {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			spec, err := fsmtest.Parse(data, "GoCancellation", m.StateActive().String(), names...)
			if err != nil {
				t.Fatal(err)
			}
			if spec.TestedCommands() != i+1 {
				t.Fatal("wrong fixture format")
			}
			err = fsmtest.ReplayExecutions(spec, bind, func() fsmtest.ExecutionAdapter {
				db := setup(t, ":memory:")
				return fsmtest.ExecutionAdapter{
					State: func() (string, error) { return state(db) },
					Send: func(id, input string) (bool, fsmtest.Execution, error) {
						for _, event := range events {
							if input == event.String() {
								c := command{db: db, id: id}
								out, err := m.Execute(t.Context(), event, c.run, &c)
								obs, readErr := c.observe()
								return out.Handled, obs, errors.Join(err, readErr)
							}
						}
						return false, fsmtest.Execution{}, fmt.Errorf("unknown event %q", input)
					},
				}
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

type miswired struct {
	m.LocalHandlers
	mutation string
}

func (h miswired) SuspendAccess(ctx context.Context) error {
	switch h.mutation {
	case "swap":
		return h.LocalHandlers.RemoveShares(ctx)
	case "repeat":
		if err := h.LocalHandlers.SuspendAccess(ctx); err != nil {
			return err
		}
	}
	return h.LocalHandlers.SuspendAccess(ctx)
}

func (h miswired) RemoveShares(ctx context.Context) error {
	switch h.mutation {
	case "swap", "misroute":
		return h.LocalHandlers.SuspendAccess(ctx)
	case "drop":
		return nil // The subscription already has no shares.
	}
	return h.LocalHandlers.RemoveShares(ctx)
}

func attempt(local []string, end fsmtest.ExecutionPhase, external ...string) []fsmtest.ExecutionStep {
	var steps []fsmtest.ExecutionStep
	for _, name := range local {
		steps = append(steps, bind("A", "", name))
	}
	steps = append(steps, fsmtest.ExecutionStep{Phase: end})
	for _, name := range external {
		steps = append(steps, bind("A", "", name))
	}
	return steps
}

func (c *command) compare(t *testing.T, committed []string, attempts ...[]fsmtest.ExecutionStep) error {
	t.Helper()
	got, err := c.observe()
	if err != nil {
		t.Fatal(err)
	}
	want := fsmtest.Execution{Attempts: attempts, Committed: committed}
	return fsmtest.CheckExecution(c.id, want, got)
}

var cancelActions = []string{"SuspendAccess", "RemoveShares", "RecordCancellation"}

// Business snapshots exclude the test observer. All four bugs have the right
// final account, notification and state. Only actual calls expose them.
type snapshot struct {
	state                                string
	access, shares, requested, confirmed bool
	delivered                            int
}

var active = snapshot{state: "GoCancellation.State.Active", access: true}
var cancelled = snapshot{state: "GoCancellation.State.Cancelled", requested: true, confirmed: true}

func cancelling(delivered int) snapshot {
	return snapshot{state: "GoCancellation.State.Cancelling", requested: true, delivered: delivered}
}

func checkSnapshot(t *testing.T, db *sql.DB, want snapshot) {
	t.Helper()
	var got snapshot
	err := db.QueryRow(`SELECT state,access,shares,requested,confirmed,(SELECT count(*) FROM delivered)
		FROM subscription`).Scan(&got.state, &got.access, &got.shares, &got.requested, &got.confirmed, &got.delivered)
	if err != nil || got != want {
		t.Fatalf("snapshot %+v, want %+v: %v", got, want, err)
	}
}

func TestMiswired(t *testing.T) {
	for _, tc := range []struct {
		name string
		at   int
	}{{"control", 0}, {"swap", 1}, {"repeat", 2}, {"drop", 2}, {"misroute", 2}} {
		t.Run(tc.name, func(t *testing.T) {
			c := command{db: setup(t, ":memory:"), id: "A", mutation: tc.name}
			out, err := m.Execute(t.Context(), m.EventCancel(), c.run, &c)
			if err != nil || !out.Handled || out.Commit != m.Committed {
				t.Fatalf("%+v: %v", out, err)
			}
			checkSnapshot(t, c.db, cancelling(1))
			err = c.compare(t, cancelActions, attempt(cancelActions, fsmtest.Committed, "NotifyProvider"))
			if tc.at == 0 {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			where := fmt.Sprintf(`command "A" attempt 1 phase transactional occurrence %d`, tc.at)
			if err == nil || !strings.Contains(err.Error(), where) {
				t.Fatalf("expected %s, got %v", where, err)
			}
		})
	}
}

func TestFirstFailure(t *testing.T) {
	local := []string{"SuspendAccess", "RemoveShares", "RemoveShares", "RecordCancellation"}
	external := []string{"NotifyProvider", "NotifyOwner"}
	for i := 1; i <= len(local)+len(external); i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			c := command{db: setup(t, ":memory:"), id: "A", failAt: i}
			out, err := m.Execute(t.Context(), m.EventBulk(), c.run, &c)
			if !errors.Is(err, errInjected) {
				t.Fatalf("expected handler error, got %+v: %v", out, err)
			}
			phase, n := "transactional", i
			if i > len(local) {
				phase, n = "afterCommit", i-len(local)
			}
			if !strings.Contains(err.Error(), fmt.Sprintf("%s occurrence %d", phase, n)) {
				t.Fatalf("missing failed call position: %v", err)
			}
			if i <= len(local) {
				if out.Commit != m.RolledBack {
					t.Fatalf("committed despite failure: %+v", out)
				}
				checkSnapshot(t, c.db, active)
				err = c.compare(t, nil, attempt(local[:i], fsmtest.RolledBack))
			} else {
				if !out.Handled || out.State != m.StateCancelling() || out.Commit != m.Committed {
					t.Fatalf("lost commit: %+v", out)
				}
				checkSnapshot(t, c.db, cancelling(n-1))
				err = c.compare(t, local, attempt(local, fsmtest.Committed, external[:n]...))
			}
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTransactionRetry(t *testing.T) {
	first := attempt(cancelActions, fsmtest.RolledBack)
	for _, tc := range []struct {
		name    string
		status  m.CommitStatus
		err     error
		db      snapshot
		durable []string
		last    []fsmtest.ExecutionStep
	}{
		{"commit", m.Committed, nil, cancelling(1), cancelActions, attempt(cancelActions, fsmtest.Committed, "NotifyProvider")},
		{"refusal", m.RolledBack, nil, cancelled, nil, attempt(nil, fsmtest.RolledBack)},
		{"unknown", m.Indeterminate, errLost, cancelling(0), cancelActions, attempt(cancelActions, fsmtest.Indeterminate)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := command{db: setup(t, ":memory:"), id: "A", retry: true, supersede: tc.name == "refusal", uncertain: tc.name == "unknown"}
			out, err := m.Execute(t.Context(), m.EventCancel(), c.run, &c)
			if !errors.Is(err, tc.err) || out.Commit != tc.status {
				t.Fatalf("%+v: %v", out, err)
			}
			if !c.uncertain && (out.Handled == c.supersede || out.State.String() != tc.db.state) {
				t.Fatalf("wrong final decision: %+v", out)
			}
			checkSnapshot(t, c.db, tc.db)
			if err := c.compare(t, tc.durable, first, tc.last); err != nil {
				t.Fatal(err)
			}
		})
	}
}
