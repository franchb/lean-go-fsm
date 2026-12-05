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
	cfg.Permit("say\"hi\n", "")
	sm.Configure("").SubstateOf("ready/着")
	sm.Configure("ready/着").Permit("reset", "start")`)
	got, err := Parse(path, "NewLink")
	if err != nil {
		t.Fatal(err)
	}
	want := []Permit{
		{"", "reset", "start"},
		{"start", "reset", "start"},
		{"start", "say\"hi\n", ""},
	}
	if !reflect.DeepEqual(got.Rows, want) {
		t.Fatalf("flattened permits = %#v, want %#v", got.Rows, want)
	}
}

func TestRejectsUnsupportedDeclarationsAtSource(t *testing.T) {
	// The caret marks the exact start of the expected diagnostic.
	for _, tc := range []struct{ name, body, message string }{
		{"dynamic", `sm.Configure("start").^PermitDynamic("go", target)`, "unsupported configuration method PermitDynamic"},
		{"callback", `sm.Configure("start").^OnEntry(action)`, "unsupported configuration method OnEntry"},
		{"guard", `sm.Configure("start").^Permit("go", "end", guard)`, "expected guard-free Permit"},
		{"computed label", `sm.Configure("start").Permit("go", ^end)`, "expected a literal UTF-8 string label"},
		{"invalid UTF-8", `sm.Configure(^"\xff")`, "expected a literal UTF-8 string label"},
		{"ambiguous", `sm.Configure("start").Permit("go", "end").^Permit("go", "elsewhere")`, "duplicate permit"},
		{"reparented", `sm.Configure("start").SubstateOf("parent").^SubstateOf("other")`, "duplicate parent"},
		{"self permit", `sm.Configure("start").Permit("go", ^"start")`, "cannot target its declaring state"},
		{"cycle", `sm.Configure("start").SubstateOf("parent")
	sm.Configure("parent").^SubstateOf("start")`, "cyclic parent"},
		{"composite target", `sm.Configure("start").Permit("go", ^"parent")
	sm.Configure("end").SubstateOf("parent")`, "is a composite"},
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
	path := writeFactory(t, `sm.Configure("one").SubstateOf("start").Permit("go", "two")`)
	_, err := Parse(path, "NewLink")
	if err == nil || !strings.Contains(err.Error(), path+":4:28:") || !strings.Contains(err.Error(), `"start" is a composite`) {
		t.Fatalf("expected a diagnostic at the composite initial, got %v", err)
	}
}
