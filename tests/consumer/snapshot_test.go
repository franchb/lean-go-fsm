package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	connection "github.com/franchb/lean-go-fsm/examples/connection/machine"
	order "github.com/franchb/lean-go-fsm/examples/order/machine"
)

func checkEveryState[S, E, A comparable](t *testing.T, states []S, events []E, step func(S, E) (S, []A)) {
	t.Helper()
	for _, state := range states {
		data, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		var restored S
		if err := json.Unmarshal(data, &restored); err != nil || restored != state {
			t.Fatalf("round trip %v through %s: got %v, %v", state, data, restored, err)
		}
		for _, event := range events {
			want, effects := step(state, event)
			got, actual := step(restored, event)
			if got != want || !slices.Equal(actual, effects) {
				t.Fatalf("resumed %v on %v: %v %v", state, event, got, actual)
			}
		}
	}
}

func TestStateSnapshots(t *testing.T) {
	checkEveryState(t, []order.State{order.StateCreated(), order.StatePaid(), order.StateShipped(), order.StateDelivered(), order.StateRefunding(), order.StateCancelled()},
		[]order.Event{order.EventPay(), order.EventShip(), order.EventDeliver(), order.EventCancel(), order.EventRefund()}, order.Step)
	checkEveryState(t, []connection.State{connection.StateIdle(), connection.StateConnecting(), connection.StateOpen(), connection.StateClosing(), connection.StateClosed(), connection.StateHandshaking()},
		[]connection.Event{connection.EventConnect(), connection.EventReady(), connection.EventClose(), connection.EventAck(), connection.EventRestartHandshake()}, connection.Step)
}

func TestRestoreValidatesBeforeChangingState(t *testing.T) {
	const paid = `{"version":1,"machine":"Order","state":"Order.State.Paid"}`
	var s order.State
	if err := json.Unmarshal([]byte(paid), &s); err != nil || !s.IsPaid() {
		t.Fatalf("restore public format: %v, %v", s, err)
	}
	for _, data := range []string{`{}`, `null`, `{"version":2,"machine":"Order","state":"Order.State.Paid"}`,
		`{"version":1,"machine":"Connection","state":"Order.State.Paid"}`, `{"version":1,"machine":"Order","state":"Order.State.Unknown"}`} {
		if err := json.Unmarshal([]byte(data), &s); err == nil || !s.IsPaid() {
			t.Errorf("invalid snapshot %s: state %v, error %v", data, s, err)
		}
	}
}
