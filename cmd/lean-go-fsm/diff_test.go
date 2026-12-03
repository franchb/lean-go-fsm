package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFiniteDiff(t *testing.T) {
	old, next := graphFixture(), graphFixture()
	next.Initial = "Demo.State.Ready"
	next.States = append(next.States, "Demo.State.New")
	next.Events = []string{"Demo.Event.Resume", "Demo.Event.Start"}
	next.Actions = append(next.Actions, "Demo.Action.New")
	next.Transitions[0].Target = "Demo.State.Paused"
	next.Transitions[0].Actions = []string{"Demo.Action.B", "Demo.Action.B", "Demo.Action.A"}
	next.Transitions[1].Event = "Demo.Event.Start"
	want := `Finite-control changes
initial "Demo.State.Paused" -> "Demo.State.Ready"
+ state "Demo.State.New"
- event "Demo.Event.Hold"
+ event "Demo.Event.Start"
+ action "Demo.Action.New"
- handler "Demo.State.Paused" on "Demo.Event.Hold" => "Demo.State.Paused" emits []
target "Demo.State.Paused" on "Demo.Event.Resume": "Demo.State.Ready" -> "Demo.State.Paused"
actions "Demo.State.Paused" on "Demo.Event.Resume": ["Demo.Action.B" "Demo.Action.A" "Demo.Action.B"] -> ["Demo.Action.B" "Demo.Action.B" "Demo.Action.A"]
+ handler "Demo.State.Paused" on "Demo.Event.Start" => "Demo.State.Paused" emits []
`
	for i := 0; i < 2; i++ {
		if got := finiteDiff(old, next); got != want {
			t.Fatalf("got:\n%s\nwant:\n%s", got, want)
		}
		slices.Reverse(next.Transitions)
	}
}

func TestFiniteDiffOrdering(t *testing.T) {
	old, next := graphFixture(), graphFixture()
	slices.Reverse(next.Transitions)
	slices.Reverse(next.States)
	if got := finiteDiff(old, next); got != "No finite-control changes.\n" {
		t.Fatal(got)
	}
	slices.Reverse(next.Events)
	want := "Finite-control changes\nevent order [\"Demo.Event.Resume\" \"Demo.Event.Hold\"] -> [\"Demo.Event.Hold\" \"Demo.Event.Resume\"]\n"
	if got := finiteDiff(old, next); got != want {
		t.Fatal(got)
	}
}

func TestDiffValidatesBothFilesBeforeReporting(t *testing.T) {
	dir := t.TempDir()
	valid := filepath.Join(dir, "old.json")
	invalid := filepath.Join(dir, "new.json")
	data, err := json.Marshal(graphFixture())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(valid, data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalid, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, pair := range [][2]string{{valid, invalid}, {invalid, valid}} {
		var out bytes.Buffer
		if err := writeDiff(&out, pair[0], pair[1]); err == nil || out.Len() != 0 {
			t.Fatalf("invalid input: err=%v, output=%q", err, out.String())
		}
	}
}
