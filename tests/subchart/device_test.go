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
		t.Fatalf("socket after retry: byte %q, error %v", b, err)
	}
}

type caller struct {
	name                                    string
	begin                                   device.Event
	waiting, hello, proof, success, failure device.State
	onSuccess, onFailure                    device.Action
}

func TestHandshake(t *testing.T) {
	for _, caller := range []caller{
		{"provision", device.EventProvision(), device.StateProvisioning(), device.StateProvisionHello(),
			device.StateProvisionProof(), device.StateProvisioned(), device.StateDenied(),
			device.ActionRegisterDevice(), device.ActionQuarantine()},
		{"reconnect", device.EventReconnect(), device.StateReconnecting(), device.StateReconnectHello(),
			device.StateReconnectProof(), device.StateOnline(), device.StateBackoff(),
			device.ActionRestoreTraffic(), device.ActionScheduleRetry()},
	} {
		for _, port := range []device.Event{device.EventFresh(), device.EventResume()} {
			for _, outcome := range []device.Event{device.EventAccept(), device.EventReject()} {
				t.Run(caller.name+"/"+port.String()+"/"+outcome.String(), func(t *testing.T) {
					caller.run(t, port, outcome)
				})
			}
		}
	}
}

func (caller caller) run(t *testing.T, port, outcome device.Event) {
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
	w = w.restore(t)
	if w.state != leaf || device.Enabled(w.state, device.EventAccept()) != (leaf == caller.proof) {
		t.Fatalf("restored %v, want %v with its accept capability", w.state, leaf)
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
	if _, err := w.peer.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("peer after return: %v", err)
	}
}
