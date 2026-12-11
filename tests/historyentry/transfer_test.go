package transfer_test

import (
	"encoding/json"
	"slices"
	"testing"

	m "example.org/transfer/machine"
)

func restore(t *testing.T, state m.State) m.State {
	t.Helper()
	data, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	var next m.State
	if err := json.Unmarshal(data, &next); err != nil {
		t.Fatal(err)
	}
	return next
}

func dispatch(t *testing.T, from m.State, event m.Event, leaf m.Node, want ...m.Action) m.State {
	t.Helper()
	to, actions := m.Step(from, event)
	if !m.Enabled(from, event) || !m.InState(to, leaf) || !slices.Equal(actions, want) {
		t.Fatalf("%v on %v reached %v with %v; want %v and %v", from, event, to, actions, leaf, want)
	}
	return to
}

func TestHistoryEntryAfterRestore(t *testing.T) {
	initial := restore(t, m.Initial())
	dispatch(t, initial, m.EventResume(), m.NodeInspect(), m.ActionOpenTransfer(), m.ActionInspectFile())
	sending := dispatch(t, initial, m.EventStart(), m.NodeSending(), m.ActionOpenTransfer(), m.ActionSendPart())
	waiting := dispatch(t, sending, m.EventSent(), m.NodeAwaitingAck(), m.ActionArmTimer())
	paused := dispatch(t, waiting, m.EventPause(), m.NodePaused(), m.ActionCancelTimer())
	saved := restore(t, paused)
	dispatch(t, saved, m.EventStart(), m.NodeSending(), m.ActionOpenTransfer(), m.ActionSendPart())
	dispatch(t, saved, m.EventResume(), m.NodeAwaitingAck(), m.ActionOpenTransfer(), m.ActionArmTimer())
}
