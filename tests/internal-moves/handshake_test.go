package handshake_test

import (
	"encoding/json"
	"slices"
	"testing"

	m "example.org/internal-moves/machine"
	"github.com/franchb/lean-go-fsm/deadline"
)

func TestRetryKeepsSocket(t *testing.T) {
	type snapshot struct {
		State m.State
		Timer deadline.Snapshot
	}
	client := snapshot{m.Initial(), deadline.New("connection-1/handshake")}
	timer := deadline.Rule[m.Action, m.Event]{
		Arm: m.ActionArmHandshakeTimer(), Cancel: m.ActionCancelHandshakeTimer(),
		Timeout: m.EventHandshakeTimeout(), Delay: 10,
	}
	var opens, closes int
	dispatch := func(now uint64, event m.Event, target m.Node, want ...m.Action) {
		t.Helper()
		next, actions := m.Step(client.State, event)
		if !m.Enabled(client.State, event) || !m.InState(next, target) || !slices.Equal(actions, want) {
			t.Fatalf("%v on %v = %v %v, want %v %v", client.State, event, next, actions, target, want)
		}
		clock, err := timer.Apply(client.Timer, actions, now)
		if err != nil {
			t.Fatal(err)
		}
		if clock.Active() != m.InState(next, m.NodeHandshaking()) || m.Enabled(next, timer.Timeout) != clock.Active() {
			t.Fatalf("timer ownership after %v in %v", event, next)
		}
		for _, action := range actions {
			switch action {
			case m.ActionOpen():
				opens++
			case m.ActionBeginClose():
				closes++
			}
		}
		client = snapshot{next, clock}
	}
	pending := func(activation, due uint64) deadline.Token {
		t.Helper()
		token, tick, ok := client.Timer.Pending()
		if !ok || token.Activation != activation || tick != due {
			t.Fatalf("pending %v at %d, want activation %d at %d", token, tick, activation, due)
		}
		return token
	}

	dispatch(0, m.EventConnect(), m.NodeConnecting(), m.ActionDial())
	dispatch(1, m.EventReady(), m.NodeOpen(), m.ActionOpen())
	open := client.State
	dispatch(2, m.EventRestartHandshake(), m.NodeHandshaking(), m.ActionResetHandshake(), timer.Arm)
	first := pending(1, 12)
	dispatch(3, m.EventRestartHandshake(), m.NodeHandshaking(), timer.Cancel, m.ActionResetHandshake(), timer.Arm)
	second := pending(2, 13)

	raw, err := json.Marshal(client)
	if err != nil {
		t.Fatal(err)
	}
	client = snapshot{}
	if err := json.Unmarshal(raw, &client); err != nil {
		t.Fatal(err)
	}
	if !m.InState(client.State, m.NodeConnected()) || pending(2, 13) != second {
		t.Fatal("lost parent or child activation on restore")
	}
	dispatch(4, m.EventRestartHandshake(), m.NodeHandshaking(), timer.Cancel, m.ActionResetHandshake(), timer.Arm)
	for _, old := range []deadline.Token{first, second} {
		clock, _, ok := timer.Deliver(client.Timer, old, 14)
		if ok {
			t.Fatalf("accepted retired timer %v", old)
		}
		client.Timer = clock
	}
	pending(3, 14)
	if opens != 1 || closes != 0 {
		t.Fatalf("after retries: %d opens, %d closes", opens, closes)
	}
	dispatch(15, m.EventReady(), m.NodeOpen(), timer.Cancel)
	if client.State != open {
		t.Fatal("retry changed the connected history slot")
	}
	dispatch(16, m.EventClose(), m.NodeClosing(), m.ActionBeginClose())
	dispatch(17, m.EventAck(), m.NodeClosed(), m.ActionRelease())
	if opens != 1 || closes != 1 {
		t.Fatalf("after shutdown: %d opens, %d closes", opens, closes)
	}
}
