package gotable

import (
	"bytes"
	"errors"
	"math"
	"testing"

	"github.com/franchb/lean-go-fsm/deadline"
)

func TestTimedCallsValidation(t *testing.T) {
	type rule = Timer[string, string, string]
	chart := Subchart[string, string, string, string, string]{
		Name: "Session", Initial: "idle", States: []string{"idle"},
		Child: Chart[string, string, string]{Initial: "a", Nodes: []Node[string, string]{{ID: "a"}, {ID: "end"}},
			Events: []string{"go", "tick"}, Actions: []string{"arm", "cancel"}, Timers: []rule{{Owner: "a", Target: "end", Arm: "arm", Cancel: "cancel", Timeout: "tick", Delay: 1}}},
		Entries: map[string]string{"start": "a"}, Exits: map[string]string{"end": "done"},
		Calls: []Call[string, string, string, string, string]{{Site: "one", Source: "idle", Event: "go", Entry: "start", Returns: map[string]Return[string, string]{"done": {Target: "idle"}}}}}
	tab, err := chart.Flatten()
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err = tab.Write(&b); err != nil {
		t.Fatal(err)
	}
	m, err := StartTimedCalls(b.String(), "example")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.Dispatch("go", math.MaxUint64); !errors.Is(err, deadline.ErrExhausted) || m.State() != "idle" {
		t.Fatal(err)
	}
	if _, err = m.Dispatch("go", 1); err != nil {
		t.Fatal(err)
	}
	tok, _, _ := m.Pending("tick")
	raw, err := m.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = RestoreTimedCalls(b.String(), "foreign", raw); !errors.Is(err, ErrCheckpoint) {
		t.Fatal(err)
	}
	if _, err = RestoreTimedCalls(b.String(), "example", raw[:len(raw)-1]); !errors.Is(err, ErrCheckpoint) {
		t.Fatal(err)
	}
	tok.Token.Owner = "foreign"
	if d, err := m.Deliver(tok, 2); err != nil || d.Handled {
		t.Fatal(d)
	}
	chart.Calls[0].OwnerEntry = []string{"arm"}
	if _, err = chart.Flatten(); err == nil {
		t.Fatal("site emitted a timer marker")
	}
	chart.Calls[0].OwnerEntry = nil
	chart.Calls[0].Event = "tick"
	if _, err = chart.Flatten(); err == nil {
		t.Fatal("site used a timeout")
	}
}
