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

func TestCallbackFreeFactoryUsingSecondImportAlias(t *testing.T) {
	src := strings.Replace(factory, "import lib", "import first \"github.com/looplab/fsm\"\nimport lib", 1)
	src += "\nvar _ = first.NewFSM\n"
	if _, err := parseSource(t, src); err != nil {
		t.Fatal(err)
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

func TestNotificationSubset(t *testing.T) {
	src := strings.Replace(factory, "import lib", "import ctx \"context\"\nimport lib", 1)
	src = strings.Replace(src, "NewDoor()", "NewDoor(emit func(string))", 1)
	src = strings.Replace(src, "lib.Callbacks{}", `lib.Callbacks{
		"after_event": func(ctx.Context, *lib.Event) { emit("notify") },
		"before_wait": func(_ ctx.Context, _ *lib.Event) { emit("notify") },
	}`, 1)
	table, err := parseSource(t, src)
	if err != nil {
		t.Fatal(err)
	}
	if got := table.RowEffects(Row{"done", "wait", "done"}); !reflect.DeepEqual(got, []string{"notify", "notify"}) {
		t.Fatalf("one effect ID registered on two hooks: %v", got)
	}
	// Upstream registers named state hooks only for endpoints of event descriptors.
	orphan := strings.Replace(src, `NewFSM("idle"`, `NewFSM("orphan"`, 1)
	orphan = strings.Replace(orphan, "before_wait", "leave_orphan", 1)
	if _, err := parseSource(t, orphan); err == nil || !strings.Contains(err.Error(), "unknown state") {
		t.Fatalf("accepted a hook that looplab ignores: %v", err)
	}
	for _, tc := range []struct{ old, replacement string }{
		{"after_event", "wait"},
		{"after_event", "after_unknown"},
		{"after_event", "before_wait"},
		{"ctx.Context", "other.Context"},
		{"*lib.Event", "*other.Event"},
		{`emit("notify")`, `emit("notify"); emit("again")`},
		{`emit("notify")`, `emit(variable)`},
		{`emit("notify")`, `go emit("notify")`},
	} {
		_, err := parseSource(t, strings.Replace(src, tc.old, tc.replacement, 1))
		if err == nil {
			t.Errorf("accepted %q in place of %q", tc.replacement, tc.old)
		}
	}
}

func TestNegatedVetoKeepsItsOwnAudit(t *testing.T) {
	src := strings.Replace(factory, "import lib", "import errlib \"errors\"\nimport ctx \"context\"\nimport lib", 1)
	src = strings.Replace(src, "NewDoor()", "NewDoor(emit func(string))", 1)
	src = strings.Replace(src, "lib.Callbacks{}", `lib.Callbacks{
        "before_wait":func(_ ctx.Context,e *lib.Event){emit("attempted");if !e.Args[0].(bool){e.Cancel(errlib.New("blocked"))}},
        "after_wait":func(ctx.Context,*lib.Event){emit("finished")},
    }`, 1)
	got, err := parseSource(t, src)
	if err != nil {
		t.Fatal(err)
	}
	want := []VetoCase{{Row: Row{"done", "wait", "done"}, Flag: false, Reason: "blocked", Effects: []string{"attempted"}}}
	if !reflect.DeepEqual(got.VetoCases(), want) {
		t.Fatalf("vetoes = %+v", got.VetoCases())
	}
	for _, tc := range []struct{ old, new string }{
		{"before_wait", "enter_done"}, {"e.Args[0]", "e.Args[1]"}, {"errlib.New", "other.New"},
		{"e.Cancel", "other.Cancel"}, {"!e.Args[0].(bool)", "dynamic()"},
	} {
		if _, err := parseSource(t, strings.Replace(src, tc.old, tc.new, 1)); err == nil {
			t.Fatalf("accepted %s", tc.new)
		}
	}
}
