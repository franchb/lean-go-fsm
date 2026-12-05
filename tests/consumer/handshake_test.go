package consumer_test

import (
	"encoding/json"
	"slices"
	"testing"

	conn "github.com/franchb/lean-go-fsm/examples/connection/machine"
)

func TestHandshakeRetryRetainsSocket(t *testing.T) {
	state := conn.Initial()
	var opens, closes int
	dispatch := func(event conn.Event, target conn.State, want ...conn.Action) {
		t.Helper()
		next, actions := conn.Step(state, event)
		if !conn.Enabled(state, event) || next != target || !slices.Equal(actions, want) {
			t.Fatalf("%v on %v = %v %v, want %v %v", state, event, next, actions, target, want)
		}
		for _, action := range actions {
			switch action {
			case conn.ActionOpen():
				opens++
			case conn.ActionBeginClose():
				closes++
			}
		}
		state = next
	}

	dispatch(conn.EventConnect(), conn.StateConnecting(), conn.ActionDial())
	dispatch(conn.EventReady(), conn.StateOpen(), conn.ActionOpen())
	dispatch(conn.EventRestartHandshake(), conn.StateHandshaking(), conn.ActionResetHandshake(), conn.ActionArmHandshakeTimer())

	snapshot, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var resumed conn.State
	if err := json.Unmarshal(snapshot, &resumed); err != nil {
		t.Fatal(err)
	}
	state = resumed
	if !conn.InState(state, conn.NodeConnected()) || state != conn.StateHandshaking() {
		t.Fatalf("restored %v outside the expected handshake", state)
	}
	dispatch(conn.EventRestartHandshake(), conn.StateHandshaking(), conn.ActionCancelHandshakeTimer(), conn.ActionResetHandshake(), conn.ActionArmHandshakeTimer())
	if opens != 1 || closes != 0 {
		t.Fatalf("after two retries: %d socket opens, %d closes", opens, closes)
	}
	dispatch(conn.EventReady(), conn.StateOpen(), conn.ActionCancelHandshakeTimer())
	dispatch(conn.EventClose(), conn.StateClosing(), conn.ActionBeginClose())
	dispatch(conn.EventAck(), conn.StateClosed(), conn.ActionRelease())
	if opens != 1 || closes != 1 {
		t.Fatalf("after shutdown: %d socket opens, %d closes", opens, closes)
	}
}
