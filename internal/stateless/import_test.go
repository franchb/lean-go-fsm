package stateless

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const header = `package service
import fsm "github.com/qmuntal/stateless"
func NewLink() *fsm.StateMachine {
	sm := fsm.NewStateMachine("start")
`

func writeFactory(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "link.go")
	if err := os.WriteFile(path, []byte(header+body+"\n	return sm\n}\n"), 0644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLocalConfigurationKeepsOriginalLabels(t *testing.T) {
	path := writeFactory(t, `
	cfg := sm.Configure("start").SubstateOf("ready/着")
	cfg.Permit("say\"hi\n", "").Permit("connect", "ready/着")
	sm.Configure("").SubstateOf("nested")
	sm.Configure("nested").SubstateOf("ready/着").InitialTransition("")
	sm.Configure("ready/着").InitialTransition("nested").Permit("reset", "start")`)
	got, err := Parse(path, "NewLink")
	if err != nil {
		t.Fatal(err)
	}
	want := []Row{
		{"", "reset", "start"},
		{"start", "connect", ""},
		{"start", "reset", "start"},
		{"start", "say\"hi\n", ""},
	}
	if !reflect.DeepEqual(got.Declarations, []Declaration{{"start", "say\"hi\n", new(""), nil}, {"start", "connect", new("ready/着"), nil}, {"ready/着", "reset", new("start"), nil}}) {
		t.Errorf("original declarations = %#v", got.Declarations)
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("flattened permits = %#v, want %#v", got.Rows, want)
	}
}

func TestOnlyIgnoresDefineAlphabet(t *testing.T) {
	path := writeFactory(t, `sm.Configure("start").SubstateOf("parent")
	sm.Configure("sibling").SubstateOf("parent").Ignore("")
	sm.Configure("parent").Ignore("ping")`)
	got, err := Parse(path, "NewLink")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Events, []string{"", "ping"}) {
		t.Errorf("events = %q", got.Events)
	}
	want := []Row{{"sibling", "", "sibling"}, {"sibling", "ping", "sibling"}, {"start", "ping", "start"}}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Errorf("rows = %#v, want %#v", got.Rows, want)
	}
}

func TestRejectsUnsupportedDeclarationsAtSource(t *testing.T) {
	// The caret marks the exact start of the expected diagnostic.
	for _, tc := range []struct{ name, body, message string }{
		{"dynamic", `sm.Configure("start").^PermitDynamic("go", target)`, "unsupported configuration method PermitDynamic"},
		{"callback", `sm.Configure("start").^OnEntry(action)`, "unsupported configuration method OnEntry"},
		{"guard", `sm.Configure("start").Permit("go", "end", ^guard)`, "expected an inline guard"},
		{"computed label", `sm.Configure("start").Permit("go", ^end)`, "expected a literal UTF-8 string label"},
		{"invalid UTF-8", `sm.Configure(^"\xff")`, "expected a literal UTF-8 string label"},
		{"ambiguous permits", `sm.Configure("start").Permit("go", "end").^Permit("go", "elsewhere")`, "duplicate declaration"},
		{"ignore after permit", `sm.Configure("start").Permit("go", "end").^Ignore("go")`, "duplicate declaration"},
		{"permit after ignore", `sm.Configure("start").Ignore("go").^Permit("go", "end")`, "duplicate declaration"},
		{"ambiguous ignores", `sm.Configure("start").Ignore("go").^Ignore("go")`, "duplicate declaration"},
		{"guarded ignore", `sm.Configure("start").Ignore("go", ^guard)`, "expected an inline guard"},
		{"variadic ignore", `sm.Configure("start").^Ignore(guards...)`, "expected Ignore"},
		{"computed ignore", `sm.Configure("start").Ignore(^event)`, "expected a literal UTF-8 string label"},
		{"reparented", `sm.Configure("start").SubstateOf("parent").^SubstateOf("other")`, "duplicate parent"},
		{"self permit", `sm.Configure("start").Permit("go", ^"start")`, "cannot target its declaring state"},
		{"cycle", `sm.Configure("start").SubstateOf("parent")
	sm.Configure("parent").^SubstateOf("start")`, "cyclic parent"},
		{"composite target", `sm.Configure("start").Permit("go", ^"parent")
	sm.Configure("end").SubstateOf("parent")`, "is a composite"},
		{"invalid initial child", `sm.Configure("start").Permit("go", "root")
	sm.Configure("root").InitialTransition(^"grandchild")
	sm.Configure("middle").SubstateOf("root")
	sm.Configure("grandchild").SubstateOf("middle")`, "must be an immediate child"},
		{"self initial child", `sm.Configure("start").InitialTransition(^"start")`, "must be an immediate child"},
		{"unknown child", `sm.Configure("").InitialTransition(^"missing")`, "must be an immediate child"},
		{"duplicate default", `sm.Configure("root").InitialTransition("first").^InitialTransition("second")`, "duplicate initial transition"},
		{"nonliteral default", `sm.Configure("root").InitialTransition(^child)`, "expected a literal UTF-8 string label"},
		{"missing default argument", `sm.Configure("root").^InitialTransition()`, "expected InitialTransition(child)"},
		{"incomplete nested entry", `sm.Configure("start").Permit("go", ^"root")
	sm.Configure("root").InitialTransition("middle")
	sm.Configure("middle").SubstateOf("root")
	sm.Configure("leaf").SubstateOf("middle")`, `"middle" is a composite without an initial child`},
		{"conditional configuration", `^if ok { sm.Configure("start").Permit("go", "end") }`, "expected a literal state configuration"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, after, _ := strings.Cut(tc.body, "^")
			path := writeFactory(t, before+after)
			_, err := Parse(path, "NewLink")
			prefix := header + before
			pos := fmt.Sprintf("%s:%d:%d: NewLink: ", path, strings.Count(prefix, "\n")+1, len(prefix)-strings.LastIndex(prefix, "\n"))
			if err == nil || !strings.HasPrefix(err.Error(), pos) || !strings.Contains(err.Error(), tc.message) {
				t.Fatalf("got %v, want %q with %q", err, pos, tc.message)
			}
		})
	}
}

func TestInitialMustBeALeaf(t *testing.T) {
	path := writeFactory(t, `sm.Configure("start").InitialTransition("one")
	sm.Configure("one").SubstateOf("start").Permit("go", "two")`)
	_, err := Parse(path, "NewLink")
	if err == nil || !strings.Contains(err.Error(), path+":4:28:") || !strings.Contains(err.Error(), `"start" is a composite`) {
		t.Fatalf("expected a diagnostic at the composite initial, got %v", err)
	}
}

func TestByteGuardSubset(t *testing.T) {
	const byteGuard = "func(_ ctx.Context, args ...any) bool {"
	writeGuard := func(t *testing.T, guards string) string {
		t.Helper()
		path := writeFactory(t, "sm.Configure(\"start\").Ignore(\"go\", "+guards+")")
		src, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		src = []byte(strings.Replace(string(src), "import fsm", "import ctx \"context\"\nimport fsm", 1))
		if err := os.WriteFile(path, src, 0644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	path := writeGuard(t, byteGuard+"x := args[0].(byte); return 0x1 < x && x <= 0b101 && 3 != x },"+
		byteGuard+"return args[0].(uint8) != 4 }")
	model, err := Parse(path, "NewLink")
	if err != nil {
		t.Fatal(err)
	}
	want := []Interval{{2, -1}, {3, 0}, {5, -1}, {6, 0}, {256, -1}}
	if !model.Guarded || !reflect.DeepEqual(model.Dispatch[0].Intervals, want) {
		t.Fatalf("guard partition = %v, want %v", model.Dispatch, want)
	}
	for _, body := range []string{
		"return args[1].(uint8) == 1", "return args[0].(uint16) == 1", "return args[0].(byte) < 256",
		"return args[0].(byte) < dynamic", "return args[0].(byte) < 3 || args[0].(byte) > 9",
		"x := args[0].(byte); audit(x); return x < 3", "return check(args[0])",
	} {
		t.Run(body, func(t *testing.T) {
			if _, err := Parse(writeGuard(t, byteGuard+body+"}"), "NewLink"); err == nil {
				t.Fatalf("accepted %s", body)
			}
		})
	}
}

func TestRefusesShadowedGuardTypes(t *testing.T) {
	// An interface-valued argument and an untyped constant compare as
	// interface{} and int. A dispatched uint8(2) would not equal that int.
	for _, tc := range []struct {
		name, asserted, declared string
		sibling                  bool
	}{
		{"same-file byte", "byte", "byte", false},
		{"sibling uint8", "uint8", "uint8", true},
		{"sibling bool", "uint8", "bool", true},
		{"same-file any", "byte", "any", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeFactory(t, `sm.Configure("start").Ignore("go", func(_ context.Context, args ...any) bool {
return args[0].(`+tc.asserted+`) == 2 })`)
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			body := strings.Replace(string(src), "import fsm", "import \"context\"\nimport fsm", 1)
			shadow := "\ntype " + tc.declared + " = interface{}\n"
			if tc.sibling {
				if err := os.WriteFile(filepath.Join(filepath.Dir(path), "types.go"), []byte("package service\n"+shadow), 0644); err != nil {
					t.Fatal(err)
				}
			} else {
				body += shadow
			}
			if err := os.WriteFile(path, []byte(body), 0644); err != nil {
				t.Fatal(err)
			}
			_, err = Parse(path, "NewLink")
			if err == nil || !strings.Contains(err.Error(), "expected predeclared "+tc.declared+"; shadowed by type at ") {
				t.Fatalf("got %v", err)
			}
		})
	}
}
