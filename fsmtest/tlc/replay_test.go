package tlc_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/franchb/lean-go-fsm/fsmtest/tlc"
)

// A closing edge leads back to the first state. Its object keys have a
// different order in the state table and the edge.
const loop = `{"counterexample":{
	"state":[[1,{"x":0,"y":1}],[2,{"x":1,"y":1}]],
	"action":[
		[[1,{"x":0,"y":1}],{"name":"Up","location":{"module":"Toggle","beginLine":4,"beginColumn":7}},[2,{"x":1,"y":1}]],
		[[2,{"x":1,"y":1}],{"name":"Down"},[1,{"y":1,"x":0}]]
	]}}`

type rule = tlc.Rule[string, []string]

func project(s tlc.Step) (string, []string, error) {
	return s.Action, []string{s.Action, "ok"}, nil
}

func TestReplayLoop(t *testing.T) {
	var calls []string
	rules := map[string]rule{"Up": {Map: project}, "Down": {Map: project}}
	err := tlc.Replay([]byte(loop), rules, func(in string) ([]string, error) {
		calls = append(calls, in)
		return []string{in, "ok"}, nil
	})
	if err != nil || strings.Join(calls, ",") != "Up,Down" {
		t.Fatalf("calls %v, error %v", calls, err)
	}
}

func TestFirstDivergence(t *testing.T) {
	rules := map[string]rule{"Up": {Map: project}, "Down": {Map: project}}
	lost := errors.New("lost reply")
	for _, failure := range []error{nil, lost} {
		calls := 0
		err := tlc.Replay([]byte(loop), rules, func(in string) ([]string, error) {
			calls++
			return []string{"ok", in}, failure
		})
		if calls != 1 || err == nil || !strings.Contains(err.Error(), "step 1 (Up, state 1 -> 2) at Toggle:4:7") {
			t.Fatalf("calls %d, error %v", calls, err)
		}
		if failure == nil && !strings.Contains(err.Error(), "got [ok Up], want [Up ok]") {
			t.Fatal(err)
		}
		if failure != nil && !errors.Is(err, lost) {
			t.Fatal(err)
		}
	}
}

func unexpected(string) ([]string, error) {
	panic("invalid trace reached handler")
}

func TestRequireExplicitMapping(t *testing.T) {
	badContext := errors.New("missing parameter")
	fail := func(tlc.Step) (string, []string, error) { return "", nil, badContext }
	for _, tc := range []struct {
		name  string
		rules map[string]rule
		want  string
	}{
		{"unknown", map[string]rule{"Up": {Map: project}}, "unmapped action"},
		{"case", map[string]rule{"Up": {Map: project}, "down": {Ignore: true}}, "unmapped action"},
		{"empty", map[string]rule{"Up": {Map: project}, "Down": {}}, "exactly one"},
		{"both", map[string]rule{"Up": {Map: project}, "Down": {Map: project, Ignore: true}}, "exactly one"},
		{"map error", map[string]rule{"Up": {Map: project}, "Down": {Map: fail}}, "missing parameter"},
		{"all ignored", map[string]rule{"Up": {Ignore: true}, "Down": {Ignore: true}}, "no mapped inputs"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := tlc.Replay([]byte(loop), tc.rules, unexpected)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want %q, got %v", tc.want, err)
			}
			if tc.name != "all ignored" && !strings.Contains(err.Error(), "step 2 (Down, state 2 -> 1)") {
				t.Fatal(err)
			}
			if tc.name == "map error" && !errors.Is(err, badContext) {
				t.Fatal(err)
			}
		})
	}
	if err := tlc.Replay([]byte(loop), map[string]rule{}, nil); err == nil {
		t.Fatal("nil handler accepted")
	}
}

func TestRejectMalformedTrace(t *testing.T) {
	rules := map[string]rule{"Up": {Map: project}, "Down": {Map: project}}
	for _, tc := range []struct{ name, from, to string }{
		{"missing trace", `"counterexample"`, `"other"`},
		{"duplicate action", `"name":"Up"`, `"name":"Hidden","name":"Up"`},
		{"wrong action type", `"name":"Up"`, `"name":true`},
		{"empty action", `"name":"Up"`, `"name":""`},
		{"null edge", `[[2,{"x":1,"y":1}],{"name":"Down"},[1,{"y":1,"x":0}]]`, `null`},
		{"extra element", `{"name":"Down"}`, `{"name":"Down"},{}`},
		{"invalid state", `"x":0`, `"x":2`},
		{"missing state", `[1,{"y":1,"x":0}]`, `[3,{"y":1,"x":0}]`},
		{"wrong source", `[2,{"x":1,"y":1}],{"name":"Down"}`, `[1,{"x":0,"y":1}],{"name":"Down"}`},
		{"wrong target", `}},[2,{"x":1,"y":1}]`, `}},[1,{"x":0,"y":1}]`},
		{"trailing data", `]}}`, `]}}{}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := strings.Replace(loop, tc.from, tc.to, 1)
			if data == loop {
				t.Fatalf("missing test input %q", tc.from)
			}
			if err := tlc.Replay([]byte(data), rules, unexpected); err == nil {
				t.Fatal("malformed trace accepted")
			}
		})
	}
}
