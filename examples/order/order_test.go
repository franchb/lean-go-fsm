package order_test

import (
	"testing"

	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/internal/oracletest"
)

var model = oracletest.Model[order.State, order.Event, order.Action]{
	States: []order.State{order.StateCreated(), order.StatePaid(), order.StateShipped(), order.StateDelivered(), order.StateRefunding(), order.StateCancelled()},
	Events: []order.Event{order.EventPay(), order.EventShip(), order.EventDeliver(), order.EventCancel(), order.EventRefund()},
	Step:   order.Step,
}

func TestTransitions(t *testing.T) { model.CheckTable(t) }
func FuzzStep(f *testing.F)        { model.Fuzz(f) }
