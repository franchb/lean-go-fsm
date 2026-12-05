package consumer_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/franchb/lean-go-fsm/deferqueue"
	conn "github.com/franchb/lean-go-fsm/examples/connection/machine"
)

// The service owns the wire format of its commands, including their payloads.
type clientInput struct {
	Kind  string `json:"kind"`
	Value string `json:"value,omitempty"`
}

type clientEffect struct {
	kind, value string
}

type clientSnapshot = deferqueue.Snapshot[conn.State, clientInput]

func clientPolicy() deferqueue.Policy[conn.State, clientInput, clientEffect] {
	return deferqueue.Policy[conn.State, clientInput, clientEffect]{
		Capacity: 2,
		Holding: func(s conn.State) bool {
			return conn.InState(s, conn.NodeHandshaking())
		},
		Deferrable: func(e clientInput) bool { return e.Kind == "configure" },
		Step: func(s conn.State, e clientInput) (conn.State, []clientEffect) {
			switch e.Kind {
			case "configure":
				if s == conn.StateOpen() {
					return s, []clientEffect{{"applyConfig", e.Value}}
				}
				return s, nil
			case "ready":
				next, actions := conn.Step(s, conn.EventReady())
				var effects []clientEffect
				for _, a := range actions {
					effects = append(effects, clientEffect{"transport", a.String()})
				}
				return next, effects
			default:
				panic("unexpected client command")
			}
		},
	}
}

func TestDeferredHandshakeRestart(t *testing.T) {
	const savedPath = "LEAN_GO_FSM_TEST_DEFERRED_SNAPSHOT"
	if path := os.Getenv(savedPath); path != "" {
		restoreAndFinishHandshake(t, path)
		return
	}
	p := clientPolicy()
	state, _ := conn.Step(conn.StateOpen(), conn.EventRestartHandshake())
	s := clientSnapshot{State: state}
	for i, payload := range []string{"server=A", "server=B"} {
		next, deliveries, err := p.Dispatch(s, clientInput{"configure", payload})
		if err != nil || len(deliveries) != 0 || next.LastID != uint64(i+1) {
			t.Fatalf("defer %q = %+v, %v, %v", payload, next, deliveries, err)
		}
		s = next
	}
	rejected, deliveries, err := p.Dispatch(s, clientInput{"configure", "server=C"})
	if !errors.Is(err, deferqueue.ErrFull) || !reflect.DeepEqual(s, rejected) || len(deliveries) != 0 {
		t.Fatalf("overflow = %+v, %v, %v", rejected, deliveries, err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "connection.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestDeferredHandshakeRestart$")
	child.Env = append(os.Environ(), savedPath+"="+path)
	if out, err := child.CombinedOutput(); err != nil {
		t.Fatalf("restart: %v\n%s", err, out)
	}
}

func restoreAndFinishHandshake(t *testing.T, path string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var s clientSnapshot
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	p := clientPolicy()
	ready := clientInput{Kind: "ready"}
	next, got, err := p.Dispatch(s, ready)
	want := []deferqueue.Delivery[clientInput, clientEffect]{
		{Command: deferqueue.Command[clientInput]{ID: 3, Event: ready}, Actions: []clientEffect{{"transport", conn.ActionCancelHandshakeTimer().String()}}},
		{Command: deferqueue.Command[clientInput]{ID: 1, Event: clientInput{"configure", "server=A"}}, Actions: []clientEffect{{"applyConfig", "server=A"}}},
		{Command: deferqueue.Command[clientInput]{ID: 2, Event: clientInput{"configure", "server=B"}}, Actions: []clientEffect{{"applyConfig", "server=B"}}},
	}
	if err != nil || next.State != conn.StateOpen() || next.LastID != 3 || len(next.Pending) != 0 || !reflect.DeepEqual(got, want) {
		t.Fatalf("finish handshake = %+v, %+v, %v; want Open, %+v", next, got, err, want)
	}
	_, again, err := p.Dispatch(next, ready)
	if err != nil || len(again) != 1 || again[0].ID != 4 || len(again[0].Actions) != 0 {
		t.Fatalf("duplicate Ready = %+v, %v", again, err)
	}
}
