package looplab

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const factory = `package door
import lib "github.com/looplab/fsm"
func NewDoor() *lib.FSM {
	return lib.NewFSM("idle", lib.Events{
		{Name:"enter", Src:[]string{"idle","ready"}, Dst:"done"},
		lib.EventDesc{Dst:"done", Name:"wait", Src:[]string{"done"}},
	}, lib.Callbacks{})
}`

func parseSource(t *testing.T, src string) (Table, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "door.go")
	if err := os.WriteFile(path, []byte(src), 0600); err != nil {
		t.Fatal(err)
	}
	return Parse(path, "NewDoor")
}

func TestExpandEventDeclarations(t *testing.T) {
	got, err := parseSource(t, factory)
	if err != nil {
		t.Fatal(err)
	}
	want := Table{
		Module: "LooplabNewDoor", Initial: "idle",
		States: []string{"done", "idle", "ready"}, Events: []string{"enter", "wait"},
		Rows: []Row{{"idle", "enter", "done"}, {"ready", "enter", "done"}, {"done", "wait", "done"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestRejectUnsupportedInput(t *testing.T) {
	for _, tc := range []struct{ name, old, new, message string }{
		{"duplicate source", `"idle","ready"`, `"idle","idle"`, "duplicate transition"},
		{"overlapping declarations", `Dst:"done", Name:"wait", Src:[]string{"done"}`, `Name:"enter", Src:[]string{"ready"}, Dst:"idle"`, "duplicate transition"},
		{"callback", "lib.Callbacks{}", `lib.Callbacks{"enter_done": notify}`, "callback-free"},
		{"dynamic callbacks", "lib.Callbacks{}", "callbacks", "callback-free"},
		{"dynamic event list", "lib.Events{", "other.Events{", "lib.Events literal"},
		{"dynamic initial state", `NewFSM("idle"`, "NewFSM(initial", "string literal"},
		{"dynamic destination", `Dst:"done"`, "Dst:destination()", "string literal"},
		{"empty source list", `[]string{"idle","ready"}`, "[]string{}", "nonempty"},
		{"source expression", `"idle","ready"`, `"idle",other`, "string literal"},
		{"unknown field", `Name:"wait"`, `Label:"wait"`, "field"},
		{"duplicate field", `Dst:"done", Name:"wait"`, `Name:"done", Name:"wait"`, "field"},
		{"foreign constructor", "return lib.NewFSM", "return other.NewFSM", "NewFSM"},
		{"unrelated import", "github.com/looplab/fsm", "example.org/fsm", "import"},
		{"extra statement", "return lib.NewFSM", "setup(); return lib.NewFSM", "single return"},
		{"invalid label", `Dst:"done"`, `Dst:"two words"`, "literal matching"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseSource(t, strings.Replace(factory, tc.old, tc.new, 1))
			if err == nil || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("expected %q error, got %v", tc.message, err)
			}
		})
	}
}
