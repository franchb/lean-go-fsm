package device_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"

	device "example.org/device/machine"
	"github.com/franchb/lean-go-fsm/deferqueue"
)

type activation struct {
	Instance   string
	Generation uint64
}

type childWorkflow struct {
	Activation activation
	State      device.State
}

type childInput struct {
	Kind, Value string
}

type childEffect struct {
	Recipient string
	Value     string
	Owner     activation
}

type childSnapshot = deferqueue.ScopedSnapshot[childWorkflow, childInput, activation]
type childBatch = deferqueue.Disposition[childInput, childEffect]

func inChild(state device.State) bool {
	return state == device.StateReconnectHello() || state == device.StateReconnectProof()
}

func childStep(w childWorkflow, input childInput) (childWorkflow, []childEffect) {
	signals := map[string]device.Event{
		"reconnect": device.EventReconnect(), "resume": device.EventResume(),
		"retry": device.EventRetry(), "cancel": device.EventCancel(),
	}
	if input.Kind == "configure" {
		if inChild(w.State) {
			return w, []childEffect{{"child", input.Value, w.Activation}}
		}
		return w, []childEffect{{Recipient: "caller", Value: input.Value}}
	}
	event, ok := signals[input.Kind]
	if !ok {
		panic(input.Kind)
	}
	next, actions := device.Step(w.State, event)
	if !inChild(w.State) && inChild(next) {
		w.Activation.Generation++
	}
	w.State = next
	var effects []childEffect
	for _, a := range actions {
		effects = append(effects, childEffect{Recipient: "transport", Value: a.String()})
	}
	return w, effects
}

var scoped = deferqueue.ScopedPolicy[childWorkflow, childInput, childEffect, activation]{
	Policy: deferqueue.Policy[childWorkflow, childInput, childEffect]{
		Capacity: 2, Holding: func(w childWorkflow) bool { return w.State == device.StateReconnectProof() },
		Deferrable: func(i childInput) bool { return i.Kind == "configure" }, Step: childStep,
	},
	Activation: func(w childWorkflow) (activation, bool) { return w.Activation, inChild(w.State) },
}

func submit(t *testing.T, snapshot *childSnapshot, input childInput) childBatch {
	t.Helper()
	next, result, err := scoped.Dispatch(*snapshot, input)
	if err != nil {
		t.Fatal(err)
	}
	*snapshot = next
	return result
}

func held(t *testing.T, instance string) childSnapshot {
	t.Helper()
	var s childSnapshot
	s.State = childWorkflow{activation{instance, 0}, device.Initial()}
	submit(t, &s, childInput{Kind: "reconnect"})
	submit(t, &s, childInput{Kind: "resume"})
	for _, value := range []string{instance + "/server=A", instance + "/server=B"} {
		result := submit(t, &s, childInput{"configure", value})
		if len(result.Delivered)+len(result.Discarded) != 0 {
			t.Fatalf("queued configure had disposition %+v", result)
		}
	}
	if s.QueueOwner == nil || *s.QueueOwner != (activation{instance, 1}) || len(s.Pending) != 2 {
		t.Fatalf("queue ownership %+v", s)
	}
	return s
}

func assertReleasedToChild(t *testing.T, s *childSnapshot) {
	t.Helper()
	owner := s.State.Activation
	result := submit(t, s, childInput{Kind: "retry"})
	if s.State.State != device.StateReconnectHello() || s.QueueOwner != nil || len(s.Pending) != 0 ||
		len(result.Delivered) != 3 || len(result.Discarded) != 0 || result.Delivered[0].Event.Kind != "retry" {
		t.Fatalf("internal release = %+v, %+v", s, result)
	}
	for i, v := range []string{owner.Instance + "/server=A", owner.Instance + "/server=B"} {
		d := result.Delivered[i+1]
		if d.ID != uint64(i+3) || d.Event != (childInput{"configure", v}) || !slices.Equal(d.Actions, []childEffect{{"child", v, owner}}) {
			t.Fatalf("replayed %+v", d)
		}
	}
}

func assertRetiredOnCancel(t *testing.T, s *childSnapshot) {
	t.Helper()
	want := slices.Clone(s.Pending)
	result := submit(t, s, childInput{Kind: "cancel"})
	if s.State.State != device.StateOffline() || s.QueueOwner != nil || len(s.Pending) != 0 ||
		len(result.Delivered) != 1 || result.Delivered[0].Event.Kind != "cancel" ||
		!slices.Equal(result.Discarded, want) || len(want) != 2 || want[0].ID != 3 || want[1].ID != 4 {
		t.Fatalf("owner cancellation = %+v, %+v", s, result)
	}
	// The caller handles a new configure. The two retired commands never arrive.
	fresh := submit(t, s, childInput{"configure", "new"})
	if len(fresh.Delivered) != 1 || !slices.Equal(fresh.Delivered[0].Actions, []childEffect{{Recipient: "caller", Value: "new"}}) {
		t.Fatalf("caller deliveries %+v", fresh)
	}
	for _, kind := range []string{"reconnect", "resume", "retry"} {
		got := submit(t, s, childInput{Kind: kind})
		if len(got.Delivered) != 1 || got.Delivered[0].Event.Kind != kind || len(got.Discarded) != 0 {
			t.Fatalf("previous activation leaked on %s: %+v", kind, got)
		}
	}
	if s.State.Activation.Generation != 2 || s.State.State != device.StateReconnectHello() {
		t.Fatalf("re-entered state %+v", s)
	}
}

func TestScopedQueueRestart(t *testing.T) {
	const pathVar = "LEAN_GO_FSM_SCOPED_SNAPSHOTS"
	const modeVar = "LEAN_GO_FSM_SCOPED_DISPOSITION"
	if path := os.Getenv(pathVar); path != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var restored [2]childSnapshot
		if err := json.Unmarshal(data, &restored); err != nil {
			t.Fatal(err)
		}
		if err := scoped.Validate(restored[0]); err != nil {
			t.Fatal(err)
		}
		if os.Getenv(modeVar) == "release" {
			assertReleasedToChild(t, &restored[0])
		} else {
			assertRetiredOnCancel(t, &restored[0])
		}
		assertReleasedToChild(t, &restored[1])
		return
	}
	data, err := json.Marshal([2]childSnapshot{held(t, "one"), held(t, "two")})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "snapshots.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"release", "cancel"} {
		child := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestScopedQueueRestart$")
		child.Env = append(os.Environ(), pathVar+"="+path, modeVar+"="+mode)
		if output, err := child.CombinedOutput(); err != nil {
			t.Fatalf("restart for %s: %v\n%s", mode, err, output)
		}
	}
}
