package revocation_test

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	m "example.org/lean-executor/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

var events = []m.Event{m.EventRevoke(), m.EventRetry(), m.EventConfirm(), m.EventExpire(), m.EventBulk()}

func TestOriginalFacade(t *testing.T) {
	states := []m.State{m.StateActive(), m.StatePending(), m.StateRevoked(), m.StateExpired()}
	nodes := []m.Node{m.NodeActive(), m.NodePending(), m.NodeRevoked(), m.NodeExpired()}
	for i, state := range states {
		for j, node := range nodes {
			if m.InState(state, node) != (i == j) {
				t.Errorf("unexpected membership %v in %v", state, node)
			}
		}
		var enabled []m.Event
		for _, event := range events {
			if m.Enabled(state, event) {
				enabled = append(enabled, event)
			}
		}
		if !slices.Equal(enabled, m.EnabledEvents(state)) {
			t.Errorf("enabled events for %v: want %v", state, enabled)
		}
	}
	target, actions := m.Step(m.Initial(), m.EventBulk())
	want := []m.Action{m.ActionInvalidate(), m.ActionUnshare(), m.ActionUnshare(), m.ActionBeginRevocation(), m.ActionRequestRevocation()}
	if m.Initial() != m.StateActive() || target != m.StatePending() || !slices.Equal(actions, want) {
		t.Fatalf("bulk revocation from %v reached %v with %v", m.Initial(), target, actions)
	}
}

// This binding is the consumer's expectation, independent of the phase file.
func bind(_, _, action string) fsmtest.ExecutionStep {
	switch action {
	case "Revocation.Action.Invalidate", "Revocation.Action.Unshare", "Revocation.Action.BeginRevocation":
		return fsmtest.ExecutionStep{Phase: fsmtest.Transactional, Action: strings.TrimPrefix(action, "Revocation.Action.")}
	case "Revocation.Action.RequestRevocation":
		return fsmtest.ExecutionStep{Phase: fsmtest.AfterCommitCall, Action: "RequestRevocation"}
	default:
		return fsmtest.ExecutionStep{}
	}
}

func TestReplayExecutions(t *testing.T) {
	var names []string
	for _, e := range events {
		names = append(names, e.String())
	}
	for i, path := range []string{"singles.json", "pairs.json"} {
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			spec, err := fsmtest.Parse(data, "Revocation", m.Initial().String(), names...)
			if err != nil {
				t.Fatal(err)
			}
			if spec.TestedCommands() != i+1 {
				t.Fatalf("expected %d tested commands", i+1)
			}
			err = fsmtest.ReplayExecutions(spec, bind, func() fsmtest.ExecutionAdapter {
				db := &store{state: m.Initial()}
				return fsmtest.ExecutionAdapter{
					State: func() (string, error) { return db.state.String(), nil },
					Send: func(_, input string) (bool, fsmtest.Execution, error) {
						j := slices.Index(names, input)
						if j < 0 {
							return false, fsmtest.Execution{}, fmt.Errorf("unknown event %q", input)
						}
						c := command{db: db}
						out, got, err := c.execute(t.Context(), events[j])
						return out.Handled, got, err
					},
				}
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestAttemptBoundaries(t *testing.T) {
	local := []string{"Invalidate", "Unshare", "BeginRevocation"}
	attempt := func(n int, outcome fsmtest.ExecutionPhase) []fsmtest.ExecutionStep {
		var steps []fsmtest.ExecutionStep
		for _, name := range local[:n] {
			steps = append(steps, fsmtest.ExecutionStep{Phase: fsmtest.Transactional, Action: name})
		}
		return append(steps, fsmtest.ExecutionStep{Phase: outcome})
	}
	notify := append(attempt(3, fsmtest.Committed), fsmtest.ExecutionStep{Phase: fsmtest.AfterCommitCall, Action: "RequestRevocation"})
	for _, tc := range []struct {
		name     string
		start    m.State
		event    m.Event
		cmd      command
		handled  bool
		status   m.CommitStatus
		stored   m.State
		err      error
		writes   []string
		attempts [][]fsmtest.ExecutionStep
	}{
		{"disabled", m.StateActive(), m.EventRetry(), command{}, false, m.RolledBack, m.StateActive(), nil, nil,
			[][]fsmtest.ExecutionStep{attempt(0, fsmtest.RolledBack)}},
		{"silent confirmation", m.StateRevoked(), m.EventConfirm(), command{}, true, m.Committed, m.StateRevoked(), nil, nil,
			[][]fsmtest.ExecutionStep{attempt(0, fsmtest.Committed)}},
		{"first local error", m.StateActive(), m.EventRevoke(), command{fail: "Invalidate"}, true, m.RolledBack, m.StateActive(), errHandler, nil,
			[][]fsmtest.ExecutionStep{attempt(1, fsmtest.RolledBack)}},
		{"partial local work", m.StateActive(), m.EventRevoke(), command{fail: "Unshare"}, true, m.RolledBack, m.StateActive(), errHandler, nil,
			[][]fsmtest.ExecutionStep{attempt(2, fsmtest.RolledBack)}},
		{"retry refused", m.StateActive(), m.EventRevoke(), command{conflict: true}, false, m.RolledBack, m.StateExpired(), nil, nil,
			[][]fsmtest.ExecutionStep{attempt(3, fsmtest.RolledBack), attempt(0, fsmtest.RolledBack)}},
		{"lost reply", m.StateActive(), m.EventRevoke(), command{lostReply: true}, true, m.Indeterminate, m.StatePending(), errLost, local,
			[][]fsmtest.ExecutionStep{attempt(3, fsmtest.Indeterminate)}},
		{"committed", m.StateActive(), m.EventRevoke(), command{}, true, m.Committed, m.StatePending(), nil, local,
			[][]fsmtest.ExecutionStep{notify}},
		{"provider failed", m.StateActive(), m.EventRevoke(), command{fail: "RequestRevocation"}, true, m.Committed, m.StatePending(), errHandler, local,
			[][]fsmtest.ExecutionStep{notify}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := tc.cmd
			c.db = &store{state: tc.start}
			out, got, err := c.execute(t.Context(), tc.event)
			if !errors.Is(err, tc.err) || out.Handled != tc.handled || out.Commit != tc.status || c.db.state != tc.stored {
				t.Fatalf("decision %+v, store %v, error %v", out, c.db.state, err)
			}
			want := fsmtest.Execution{Attempts: tc.attempts, Committed: tc.writes}
			if err := fsmtest.CheckExecution("revoke", want, got); err != nil {
				t.Fatal(err)
			}
		})
	}
}
