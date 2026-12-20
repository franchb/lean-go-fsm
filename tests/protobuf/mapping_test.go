package checkout

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"example.org/orderwire/wire"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
	"github.com/franchb/lean-go-fsm/fsmtest"
	"google.golang.org/protobuf/proto"
)

func onWire(event wire.Event) (wire.Event, error) {
	data, err := proto.Marshal(&wire.Request{Event: event})
	if err != nil {
		return 0, err
	}
	var req wire.Request
	if err := proto.Unmarshal(data, &req); err != nil {
		return 0, err
	}
	return req.GetEvent(), nil
}

func TestRoundTrips(t *testing.T) {
	for name, number := range wire.Event_value {
		t.Run(name, func(t *testing.T) {
			event, err := onWire(wire.Event(number))
			if err != nil || int32(event) != number {
				t.Fatalf("wire number %d came back as %d: %v", number, event, err)
			}
			symbol, err := EventToSymbol(event)
			if number == 0 {
				if !errors.Is(err, ErrEventUnspecified) || symbol != "" {
					t.Fatalf("unspecified: %q, %v", symbol, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			back, err := EventFromSymbol(symbol)
			if err != nil || back != event {
				t.Fatalf("%d -> %q -> %d: %v", event, symbol, back, err)
			}
		})
	}
	for _, unknown := range []wire.Event{-1, 99} {
		event, err := onWire(unknown)
		if err != nil || event != unknown {
			t.Fatalf("unknown number %d: %d, %v", unknown, event, err)
		}
		if symbol, err := EventToSymbol(event); symbol != "" || !errors.Is(err, ErrEventNumber) {
			t.Fatalf("unknown number %d: %q, %v", event, symbol, err)
		}
	}
	for _, symbol := range []string{"", "Order.Event.Future"} {
		if _, err := EventFromSymbol(symbol); !errors.Is(err, ErrEventSymbol) {
			t.Fatalf("unknown symbol %q: %v", symbol, err)
		}
	}
}

// Dispatch independently of the generated reverse mapping. A swapped pair of
// symbols could pass a round trip but would send the wrong command here.
func handler(misroute bool) fsmtest.Adapter {
	routes := map[wire.Event]order.Event{
		wire.Event_EVENT_PAY:     order.EventPay(),
		wire.Event_EVENT_SHIP:    order.EventShip(),
		wire.Event_EVENT_DELIVER: order.EventDeliver(),
		wire.Event_EVENT_CANCEL:  order.EventCancel(),
		wire.Event_EVENT_REFUND:  order.EventRefund(),
	}
	if misroute {
		routes[wire.Event_EVENT_PAY] = order.EventCancel()
	}
	state := order.Initial()
	var log []string
	return fsmtest.Adapter{
		Send: func(_, symbol string) (bool, error) {
			event, err := EventFromSymbol(symbol)
			if err != nil {
				return false, err
			}
			received, err := onWire(event)
			if err != nil {
				return false, err
			}
			input, ok := routes[received]
			if !ok {
				return false, fmt.Errorf("no route for %d", received)
			}
			if !order.Enabled(state, input) {
				return false, nil
			}
			next, actions := order.Step(state, input)
			state = next
			for _, a := range actions {
				log = append(log, a.String())
			}
			return true, nil
		},
		Observe: func() (fsmtest.Observation, error) {
			return fsmtest.Observation{State: state.String(), Actions: log}, nil
		},
	}
}

func TestCheckout(t *testing.T) {
	data, err := os.ReadFile("../consumer/checkout/testdata/order-complete.json")
	if err != nil {
		t.Fatal(err)
	}
	spec, err := fsmtest.Parse(data, "Order", "Order.State.Created",
		"Order.Event.Pay", "Order.Event.Ship", "Order.Event.Deliver", "Order.Event.Cancel", "Order.Event.Refund")
	if err != nil {
		t.Fatal(err)
	}
	if err := fsmtest.Replay(spec, func() fsmtest.Adapter { return handler(false) }); err != nil {
		t.Fatal(err)
	}
	err = fsmtest.Replay(spec, func() fsmtest.Adapter { return handler(true) })
	if err == nil || !strings.Contains(err.Error(), "Order.Event.Pay") || !strings.Contains(err.Error(), "Order.State.Cancelled") {
		t.Fatalf("expected misrouted payment, got %v", err)
	}
}
