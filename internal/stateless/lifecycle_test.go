package stateless

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLifecycleSyntax(t *testing.T) {
	const source = `package service
import (
 "context"
 "github.com/qmuntal/stateless"
)
func Factory(emit func(string))*stateless.StateMachine{
 s:=stateless.NewStateMachine("open")
 s.Configure("open").OnEntry(func(context.Context,...any)error{emit("enter");return nil}).
   OnExit(func(context.Context,...any)error{emit("exit");return nil}).PermitReentry("repeat")
 return s
}`
	for _, bad := range []struct{ old, replacement string }{
		{"", ""},
		{"OnEntry(", "OnEntryFrom(computed,"},
		{"OnExit(", "OnExitWith("},
		{"return nil", "return failed"},
		{`emit("enter")`, `emit(x)`},
		{`emit("enter")`, `emit("enter");other()`},
		{"context.Context,...any", "emit context.Context, args ...any"},
		{"func(string)", "func(int)"},
		{"PermitReentry(\"repeat\")", "PermitReentry()"},
	} {
		path := filepath.Join(t.TempDir(), "f.go")
		if err := os.WriteFile(path, []byte(strings.Replace(source, bad.old, bad.replacement, 1)), 0644); err != nil {
			t.Fatal(err)
		}
		h, err := Parse(path, "Factory")
		if bad.old == "" {
			if err != nil || len(h.Rows) != 1 || strings.Join(h.Emissions[h.Rows[0]], ",") != "exit,enter" {
				t.Fatal(h, err)
			}
		} else if err == nil || !strings.Contains(err.Error(), "f.go:") {
			t.Fatal(bad, err)
		}
	}
}
