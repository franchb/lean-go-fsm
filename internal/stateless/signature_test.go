package stateless

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSignatureParsing(t *testing.T) {
	const src = `package service
import("context"; r "reflect";"github.com/qmuntal/stateless")
func Review()*stateless.StateMachine{
 sm:=stateless.NewStateMachine("a")
 sm.SetTriggerParameters("score",r.TypeOf(byte(0)),r.TypeOf(false))
 sm.SetTriggerParameters("ready",r.TypeOf(true))
 sm.SetTriggerParameters("count",r.TypeOf(uint8(0)))
 sm.Configure("a").PermitDynamic("score",func(_ context.Context,args ...any)(stateless.State,error){
 if args[1].(bool)&&args[0].(byte)>7{return "b",nil};return "c",nil
 }).Ignore("ready",func(_ context.Context,args ...any)bool{return !args[0].(bool)}).Ignore("count")
 sm.Configure("b").Permit("reset","a")
 sm.Configure("c").Permit("reset","a")
 return sm
}`
	parse := func(source string) (Hierarchy, error) {
		path := filepath.Join(t.TempDir(), "in.go")
		if err := os.WriteFile(path, []byte(source), 0644); err != nil {
			t.Fatal(err)
		}
		return Parse(path, "Review")
	}
	h, err := parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if !h.Dynamic || len(h.Signatures) != 3 {
		t.Fatal(h)
	}
	for _, d := range h.Dispatch {
		if d.Leaf == "a" && d.Event == "score" && (len(d.WhenTrue) != 2 || len(d.Intervals) != 1 || d.WhenTrue[1].Route == d.Intervals[0].Route) {
			t.Fatal(d)
		}
	}
	for _, bad := range [][2]string{
		{"byte(0)", "int(0)"}, {"r.TypeOf(true)", "readyType"}, {"args[1].(bool)", "args[0].(bool)"},
		{"args[1].(bool)", "args[2].(bool)"}, {"args[0].(byte)", "args[1].(byte)"},
		{"r.TypeOf(byte(0)),r.TypeOf(false)", "r.TypeOf(false),r.TypeOf(byte(0))"},
		{`"count",r.TypeOf`, `"score",r.TypeOf`}, {`"count",r.TypeOf`, `"unused",r.TypeOf`},
	} {
		if _, err := parse(strings.Replace(src, bad[0], bad[1], 1)); err == nil || !strings.Contains(err.Error(), "in.go:") {
			t.Fatal(bad, err)
		}
	}
}
