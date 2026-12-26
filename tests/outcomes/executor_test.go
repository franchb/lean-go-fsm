package reservation_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	m "example.org/reservation/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
)

func bindReservation(id, _, action string) fsmtest.ExecutionStep {
	switch action {
	case "GoReservation.Action.Hold":
		return fsmtest.ExecutionStep{Phase: fsmtest.Transactional, Action: "Hold", Args: []string{id}}
	case "GoReservation.Action.Log":
		return fsmtest.ExecutionStep{Phase: fsmtest.AfterCommitCall, Action: "Log", Args: []string{id}}
	}
	return fsmtest.ExecutionStep{}
}

// Record entry inside each operation. Reading Decision.Actions would miss
// swapped methods, since both mutations leave the chosen transition intact.
type reservationCalls struct {
	id     string
	steps  []fsmtest.ExecutionStep
	staged []string
}

func (c *reservationCalls) Hold(context.Context) error {
	c.steps = append(c.steps, fsmtest.ExecutionStep{Phase: fsmtest.Transactional, Action: "Hold", Args: []string{c.id}})
	c.staged = append(c.staged, "Hold")
	return nil
}

func (c *reservationCalls) Log(context.Context) error {
	c.steps = append(c.steps, fsmtest.ExecutionStep{Phase: fsmtest.AfterCommitCall, Action: "Log", Args: []string{c.id}})
	return nil
}

type swappedCalls struct{ *reservationCalls }

func (c swappedCalls) Hold(ctx context.Context) error { return c.reservationCalls.Log(ctx) }
func (c swappedCalls) Log(ctx context.Context) error  { return c.reservationCalls.Hold(ctx) }

func reservationExecutor(ctx context.Context, mutation string) fsmtest.OutcomeExecutionAdapter {
	state := m.StateNew()
	var ledger []string
	events := map[string]m.Event{
		available: m.EventReserveAvailable(), unavailable: m.EventReserveUnavailable(),
		retry: m.EventRetry(), confirm: m.EventConfirm(), audit: m.EventAudit(),
	}
	return fsmtest.OutcomeExecutionAdapter{
		State: func() (string, error) { return state.String(), nil },
		Send: func(id, input string) (bool, string, fsmtest.Execution, error) {
			event, ok := events[input]
			if !ok {
				return false, "", fsmtest.Execution{}, fmt.Errorf("unknown input %q", input)
			}
			start := len(ledger)
			calls := &reservationCalls{id: id}
			var local m.LocalHandlers = calls
			var external m.ExternalHandlers = calls
			if mutation == "swap" {
				local, external = swappedCalls{calls}, swappedCalls{calls}
			}
			run := func(_ context.Context, decide func(m.State, m.LocalHandlers) (m.Decision, error)) (m.CommitStatus, error) {
				decision, err := decide(state, local)
				if err != nil || !decision.Handled {
					calls.steps = append(calls.steps, fsmtest.ExecutionStep{Phase: fsmtest.RolledBack})
					return m.RolledBack, err
				}
				state = decision.State
				ledger = append(ledger, calls.staged...)
				calls.steps = append(calls.steps, fsmtest.ExecutionStep{Phase: fsmtest.Committed})
				return m.Committed, nil
			}
			out, err := m.Execute(ctx, event, run, external)
			got := fsmtest.Execution{Attempts: [][]fsmtest.ExecutionStep{calls.steps}, Committed: ledger[start:]}
			if mutation == "reply" && out.Result == "Reserved" {
				out.Result = "SoldOut"
			}
			return out.Handled, out.Result, got, err
		},
	}
}

func TestReservationExecutions(t *testing.T) {
	for i, data := range [][]byte{singleCommands, commandPairs} {
		spec := loadSuite(t, data, i+1)
		for _, tc := range []struct{ mutation, mismatch string }{
			{"control", ""},
			{"reply", `result="SoldOut", want "Reserved"`},
			{"swap", "attempt 1 phase transactional occurrence 1"},
		} {
			t.Run(fmt.Sprintf("%d/%s", i+1, tc.mutation), func(t *testing.T) {
				err := fsmtest.ReplayOutcomeExecutions(spec, bindReservation, func() fsmtest.OutcomeExecutionAdapter {
					return reservationExecutor(t.Context(), tc.mutation)
				})
				if tc.mismatch == "" {
					if err != nil {
						t.Fatal(err)
					}
					return
				}
				if err == nil || !strings.Contains(err.Error(), available) || !strings.Contains(err.Error(), tc.mismatch) {
					t.Fatalf("expected %s on %s, got %v", tc.mismatch, available, err)
				}
			})
		}
	}
}
