package device_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"slices"
	"testing"
	"time"

	device "example.org/device/machine"
)

// The Go parent owns the transport. Only the two lifecycle effects manage it.
type workflow struct {
	state  device.State
	socket net.Conn
	peer   net.Conn
}

func (w *workflow) step(t *testing.T, event device.Event, want device.State, effects ...device.Action) {
	t.Helper()
	if !device.Enabled(w.state, event) {
		t.Fatalf("%v disabled in %v", event, w.state)
	}
	next, actions := device.Step(w.state, event)
	if next != want || !slices.Equal(actions, effects) {
		t.Fatalf("%v + %v = %v %v, want %v %v", w.state, event, next, actions, want, effects)
	}
	for _, a := range actions {
		switch a {
		case device.ActionOpenSocket():
			if w.socket != nil {
				t.Fatal("socket already open")
			}
			w.socket, w.peer = net.Pipe()
			t.Cleanup(func() { w.socket.Close(); w.peer.Close() })
			if err := w.peer.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
				t.Fatal(err)
			}
		case device.ActionCloseSocket():
			if err := w.socket.Close(); err != nil {
				t.Fatal(err)
			}
		}
	}
	w.state = next
}

func (w workflow) restore(t *testing.T) workflow {
	t.Helper()
	var snapshot bytes.Buffer
	if err := json.NewEncoder(&snapshot).Encode(w.state); err != nil {
		t.Fatalf("saving %v: %v", w.state, err)
	}
	resumed := workflow{socket: w.socket, peer: w.peer}
	if err := json.NewDecoder(&snapshot).Decode(&resumed.state); err != nil {
		t.Fatalf("restoring child configuration: %v", err)
	}
	return resumed
}

func checkSocket(t *testing.T, original, peer net.Conn) {
	t.Helper()
	go func() { _, _ = original.Write([]byte{'H'}) }()
	var b [1]byte
	if _, err := io.ReadFull(peer, b[:]); err != nil || b[0] != 'H' {
		t.Fatalf("original socket: byte %q, error %v", b, err)
	}
}

type caller struct {
	name                                               string
	begin                                              device.Event
	waiting, hello, proof, success, failure, cancelled device.State
	onSuccess, onFailure, onCancel                     device.Action
}

var callers = []caller{
	{
		name: "provision", begin: device.EventProvision(), waiting: device.StateProvisioning(),
		hello: device.StateProvisionHello(), proof: device.StateProvisionProof(),
		success: device.StateProvisioned(), failure: device.StateDenied(), cancelled: device.StateProvisionCancelled(),
		onSuccess: device.ActionRegisterDevice(), onFailure: device.ActionQuarantine(), onCancel: device.ActionDiscardEnrollment(),
	},
	{
		name: "reconnect", begin: device.EventReconnect(), waiting: device.StateReconnecting(),
		hello: device.StateReconnectHello(), proof: device.StateReconnectProof(),
		success: device.StateOnline(), failure: device.StateBackoff(), cancelled: device.StateOffline(),
		onSuccess: device.ActionRestoreTraffic(), onFailure: device.ActionScheduleRetry(), onCancel: device.ActionStopReconnect(),
	},
}

func TestHandshake(t *testing.T) {
	for _, caller := range callers {
		for _, port := range []device.Event{device.EventFresh(), device.EventResume()} {
			for _, outcome := range []device.Event{device.EventAccept(), device.EventReject()} {
				t.Run(caller.name+"/"+port.String()+"/"+outcome.String(), func(t *testing.T) {
					caller.run(t, port, outcome)
				})
			}
		}
	}
}

func (caller caller) enter(t *testing.T, port device.Event) (workflow, device.Action) {
	t.Helper()
	initial, actions := device.Start()
	if initial != device.StateReady() || !slices.Equal(actions, []device.Action{device.ActionAwaitRequest()}) {
		t.Fatalf("start = %v %v", initial, actions)
	}
	w := workflow{state: initial}
	w.step(t, caller.begin, caller.waiting)
	leaf, entry, cancel := caller.hello, device.ActionSendHello(), device.ActionCancelHello()
	if port == device.EventResume() {
		leaf, entry, cancel = caller.proof, device.ActionCheckProof(), device.ActionCancelProof()
	}
	w.step(t, port, leaf, device.ActionBeginCall(), device.ActionOpenSocket(), device.ActionBeginHandshake(), entry)
	return w, cancel
}

func (caller caller) run(t *testing.T, port, outcome device.Event) {
	t.Helper()
	w, cancel := caller.enter(t, port)
	before := w.state
	w = w.restore(t)
	if w.state != before || device.Enabled(w.state, device.EventAccept()) != (before == caller.proof) {
		t.Fatalf("restored %v, want %v with its accept capability", w.state, before)
	}
	if outcome == device.EventReject() {
		w.step(t, outcome, caller.failure, cancel, device.ActionRecordFailure(), device.ActionEndHandshake(),
			device.ActionCloseSocket(), caller.onFailure, device.ActionNotifyCaller())
	} else {
		// Retry from either port must keep the original live socket.
		socket := w.socket
		w.step(t, device.EventRetry(), caller.hello, cancel, device.ActionResetHandshake(), device.ActionSendHello())
		checkSocket(t, socket, w.peer)
		w.step(t, device.EventAdvance(), caller.proof, device.ActionCancelHello(), device.ActionCheckProof())
		w.step(t, outcome, caller.success, device.ActionCancelProof(), device.ActionRecordSuccess(),
			device.ActionEndHandshake(), device.ActionCloseSocket(), caller.onSuccess, device.ActionNotifyCaller())
	}
	checkClosed(t, w.peer)
}

func checkClosed(t *testing.T, peer net.Conn) {
	t.Helper()
	if _, err := peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("peer after return: %v", err)
	}
}

func TestOwnerCancelsRestoredProof(t *testing.T) {
	for _, caller := range callers {
		t.Run(caller.name, func(t *testing.T) {
			w, _ := caller.enter(t, device.EventResume())
			w = w.restore(t)
			w.step(t, device.EventCancel(), caller.cancelled,
				device.ActionCancelProof(), device.ActionEndHandshake(), device.ActionCloseSocket(),
				caller.onCancel, device.ActionNotifyCaller())
			checkClosed(t, w.peer)
			next, actions := device.Step(w.state, device.EventCancel())
			if device.Enabled(w.state, device.EventCancel()) || next != w.state || len(actions) != 0 {
				t.Fatalf("repeat cancel from %v returned %v, %v", w.state, next, actions)
			}
		})
	}
}

func TestChildConsumesCancelOnOriginalSocket(t *testing.T) {
	for _, caller := range callers {
		t.Run(caller.name, func(t *testing.T) {
			w, _ := caller.enter(t, device.EventFresh())
			original := w.socket
			w = w.restore(t)
			w.step(t, device.EventCancel(), caller.hello)
			checkSocket(t, original, w.peer)
		})
	}
}

func TestChildWildcardRestartsWhenOwnerDeclines(t *testing.T) {
	for _, caller := range callers {
		t.Run(caller.name, func(t *testing.T) {
			w, _ := caller.enter(t, device.EventResume())
			w = w.restore(t)
			original := w.socket
			w.step(t, device.EventFresh(), caller.hello,
				device.ActionCancelProof(), device.ActionResetHandshake(), device.ActionSendHello())
			checkSocket(t, original, w.peer)
		})
	}
}
