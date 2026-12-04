package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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
		if err := writeDiff(&out, pair[0], pair[1], diffOptions{checkSnapshots: true}); err == nil || out.Len() != 0 {
			t.Fatalf("invalid input: err=%v, output=%q", err, out.String())
		}
	}
}

// Exercise the installed command's exit statuses as a CI consumer would.
func TestSnapshotCheckCLI(t *testing.T) {
	dir := t.TempDir()
	cli := filepath.Join(dir, "lean-go-fsm")
	if out, err := exec.Command("go", "build", "-o", cli, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	write := func(name string, table modelTable) string {
		t.Helper()
		data, err := json.Marshal(table)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	run := func(code int, contains string, args ...string) {
		t.Helper()
		cmd := exec.Command(cli, append([]string{"diff"}, args...)...)
		output, err := cmd.CombinedOutput()
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != code || !strings.Contains(string(output), contains) {
			t.Fatalf("%v: got %v, %s; want exit %d containing %q", args, err, output, code, contains)
		}
	}
	old := graphFixture()
	old.States = append(old.States, "Demo.State.Remembered")
	base := write("old.json", old)
	next := graphFixture()
	next.States = append(next.States, "Demo.State.Renamed")
	renamed := write("renamed.json", next)
	run(0, "No finite-control changes.", "--check-snapshots", base, base)
	run(3, "- state \"Demo.State.Remembered\"", "--check-snapshots", base, renamed)
	run(0, "+ state \"Demo.State.Renamed\"", base, renamed)

	next.States = append(next.States, old.States[2])
	next.Initial = "Demo.State.Ready"
	next.Transitions[0].Actions = []string{}
	compatible := write("compatible.json", next)
	run(0, "actions ", "--check-snapshots", base, compatible)

	other := modelTable{Schema: tableSchema, Machine: "Other", Initial: "Other.State.Ready", States: []string{"Other.State.Ready"}, Events: []string{}, Actions: []string{}, Transitions: []transition{}}
	run(3, "state snapshot migration required", "--check-snapshots", base, write("other.json", other))
	run(1, "unsupported table schema", "--check-snapshots", base, write("invalid.json", modelTable{}))
	run(2, "usage:", "--check-snapshots", base)
	run(2, "usage:", "--from", old.Initial, base, base)
	run(2, "expected an old state ID", "--witness", "--from=", base, base)
	run(1, "unknown start state", "--witness", "--from", "unknown", base, base)
	run(1, "no corresponding start state", "--witness", "--from", old.States[2], base, renamed)
	run(0, `"found": true`, "--witness", base, compatible)
	run(3, `"found": false`, "--witness", "--check-snapshots", base, renamed)
}
