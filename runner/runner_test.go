package runner_test

import (
	"errors"
	"slices"
	"testing"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/runner"
)

func TestPersistenceFailureAndRetry(t *testing.T) {
	offline := errors.New("offline")
	attempts := 0
	r := runner.New(order.StateCreated(), order.Step, func(previous order.State, e order.Event, next order.State, as []order.Action) error {
		attempts++
		if previous != order.StateCreated() || e != order.EventPay() || next != order.StatePaid() || !slices.Equal(as, []order.Action{order.ActionCharge()}) {
			t.Fatal("unexpected proposed transition")
		}
		as[0] = order.ActionRefund()
		if attempts == 1 {
			return offline
		}
		return nil
	})
	if as, err := r.Dispatch(order.EventPay()); !errors.Is(err, offline) || len(as) != 0 || r.State() != order.StateCreated() {
		t.Fatal("failed save advanced the runner")
	}
	if as, err := r.Dispatch(order.EventPay()); err != nil || !slices.Equal(as, []order.Action{order.ActionCharge()}) || r.State() != order.StatePaid() {
		t.Fatal("retry did not return the original action and commit")
	}
}

func TestRunWithoutPersistence(t *testing.T) {
	r := runner.New(order.StateShipped(), order.Step, nil)
	as, err := r.Dispatch(order.EventDeliver())
	if err != nil || r.State() != order.StateDelivered() || !slices.Equal(as, []order.Action{order.ActionConfirm(), order.ActionCloseOrder()}) {
		t.Fatalf("unexpected delivery: %v %v %v", r.State(), as, err)
	}
}
